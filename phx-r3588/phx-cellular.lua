-- SPDX-License-Identifier: GPL-2.0-only

local fs = require "nixio.fs"
local http = require "luci.http"
local util = require "luci.util"

local M = {}

function M.enabled(uci)
	return uci:get("network", "wwan", "proto") == "ncm" and
		uci:get("network", "wwan", "device") == "/dev/phx-fm650-at"
end

local function query(group)
	local result = {}
	local failed
	local command
	local output = util.exec("/usr/libexec/phx-fm650-query " .. group)
	for line in output:gmatch("[^\r\n]+") do
		if line == "#busy" then
			return result, "busy"
		elseif line == "#failed" then
			failed = true
		elseif line:sub(1, 1) == "#" then
			command = line:sub(2)
			result[command] = {}
		elseif command and line ~= command then
			table.insert(result[command], line)
		end
	end
	return result, failed and "failed" or nil
end

local function first(replies, command)
	return (replies[command] or {})[1] or ""
end

local function first_matching(replies, command, prefix)
	for _, line in ipairs(replies[command] or {}) do
		if line:sub(1, #prefix) == prefix then
			return line:sub(#prefix + 1):match("^%s*(.-)%s*$")
		end
	end
	return ""
end

local function module_temperature(replies)
	local raw = first_matching(replies, "AT+MTSM=1", "+MTSM:")
	local value = tonumber(raw:match("^%-?%d+$"))
	if value and value >= -40 and value <= 125 then return value end
end

local function registered(code)
	return code == 1 or code == 5
end

local function active_slot(replies)
	local id = tonumber(first_matching(replies, "AT+GTDUALSIM?", "+GTDUALSIM:"):match("^([01]),"))
	return id and id + 1 or nil
end

local function has_write_access(uci, config)
	local session = uci:get_session_id()
	if not session then
		return false
	end
	local allowed = util.ubus("session", "access", {
		ubus_rpc_session = session, scope = "uci", object = config, ["function"] = "write"
	})
	return type(allowed) == "table" and allowed.access == true
end

local function sim_write_access(uci)
	return has_write_access(uci, "modem") and has_write_access(uci, "network")
end

local access = {
	[0] = "GSM", [2] = "UMTS", [3] = "EDGE", [4] = "HSDPA",
	[5] = "HSUPA", [6] = "HSPA", [7] = "LTE", [8] = "EC-GSM-IoT",
	[9] = "NB-IoT", [10] = "LTE/5GC", [11] = "5G NR SA",
	[12] = "5G NR SA", [13] = "5G NR NSA"
}

local function send(data)
	http.header("Cache-Control", "no-store")
	http.prepare_content("application/json")
	http.write_json(data)
end

local names = {}
for company, codes in pairs({
    ['中国移动'] = '00 02 04 07 08 13', ['中国联通'] = '01 06 09 10',
    ['中国电信'] = '03 05 11 12', ['中国广电'] = '15'
}) do
    for code in codes:gmatch('%d+') do names['460' .. code] = company end
end

local function serving(replies)
    local in_service = false
    for _, line in ipairs(replies['AT+GTCCINFO?'] or {}) do
        if line:lower():find('service cell', 1, true) then in_service = true
        elseif line:lower():find('neighbor', 1, true) then in_service = false
        elseif in_service then
            local mcc,mnc,tac,cell = line:match('^%s*1,%s*%d+,%s*(%d%d%d),%s*(%d+),%s*(%x+),%s*(%x+)')
            if mcc then
                local rat,band = line:match('^%s*1,%s*(%d+),[^,]+,[^,]+,[^,]+,[^,]+,[^,]+,[^,]+,%s*(%d+)')
                local prefix = ({ ['9']='n', ['4']='B' })[rat]
                return mcc .. (#mnc == 1 and '0' or '') .. mnc, tac, cell, prefix and prefix .. band
            end
        end
    end
end

-- Parse the active SIM within the same locked batch as the radio status.
local identity_commands = {phone='AT+CNUM', imei='AT+CGSN', imsi='AT+CIMI', iccid='AT+ICCID'}
local function identity_value(field, lines)
	for _, line in ipairs(lines or {}) do
		if field == 'phone' then
			-- CNUM may omit the alpha tag or quote it (including commas).
			local rest = line:match('^%+CNUM:%s*"[^"]*"%s*,%s*(.*)$') or
				line:match('^%+CNUM:%s*[^,]*,%s*(.*)$')
			if rest then
				local n, typ = rest:match('^"(%+?%d+)"%s*,%s*(%d+)')
				if not n then n, typ = rest:match('^(%+?%d+)%s*,%s*(%d+)') end
				if n then
					local digits = n:gsub('^%+', '')
					if #digits >= 3 and #digits <= 15 and not digits:match('^0+$') then
						return typ == '145' and '+' .. digits or n
					end
				end
			end
		elseif field == 'iccid' then
			local id = line:match('^%+ICCID:%s*"?(%x+)"?%s*$')
			if id and #id >= 18 and #id <= 22 then return id end
		else
			local id = line:match('^%s*(%d+)%s*$')
			if id and ((field == 'imei' and #id == 15) or
				(field == 'imsi' and #id >= 6 and #id <= 15)) then return id end
		end
	end
end

-- A numeric SIP username may be an IMSI. Only trust international SIP
-- numbers, and prefer a tel URI if the network provides both.
local function ims_phone(lines, imsi)
	local sip
	for _, line in ipairs(lines or {}) do
		local body = line:match('^%+SPPAURI:%s*(.*)')
		if body then
			for uri in body:lower():gmatch('[^%s,<>"]+') do
				local scheme, number = uri:match('^(%a+):([^@;?]+)')
				if number then
					number = number:gsub('[().%-]', '')
					local digits = number:match('^%+?(%d+)$')
					if digits and #digits >= 3 and #digits <= 15 and digits ~= imsi
						and not digits:match('^0+$') then
						if scheme == 'tel' then return number end
						if (scheme == 'sip' or scheme == 'sips') and number:sub(1,1) == '+'
							and uri:find('@', 1, true) then sip = sip or number end
					end
				end
			end
		end
	end
	return sip
end

-- Store only device state. Permissions and UCI values belong to the caller.
local nixio = require 'nixio'
local json = require 'luci.jsonc'
local cache = '/var/run/phx-cellular-overview.json'
local ttl = 10
local function collect(preload)
	local wan = util.ubus("network.interface.wwan", "status", {}) or {}
	local dhcp = util.ubus("network.interface.wwan_4", "status", {}) or {}
	local dhcp6 = util.ubus("network.interface.wwan_6", "status", {}) or {}
	local address = (dhcp["ipv4-address"] or {})[1]
	local address6 = (dhcp6["ipv6-address"] or {})[1]
	local prefix6 = (dhcp6["ipv6-prefix"] or {})[1]
	local gateway
	for _, route in ipairs(dhcp.route or {}) do
		if route.target == "0.0.0.0" and route.mask == 0 then
			gateway = route.nexthop
			break
		end
	end

	local detected = fs.access("/dev/phx-fm650-at") and true or false
	local diag = fs.access("/dev/phx-fm650-diag") and true or false
	local state = "disconnected"
	if not detected then
		state = "missing"
	elseif wan.pending then
		state = "connecting"
	elseif wan.up then
		if dhcp.up and address then
			state = "addressed"
		elseif dhcp6.up and address6 then
			state = "addressed6"
		else
			state = "addressing"
		end
	elseif wan.autostart == false then
		state = "disabled"
	end
	local replies, error = {}, nil
	if diag then
		replies, error = query(preload and "overview" or "status")
	end
	local responding = first(replies, "AT") == "OK"
	local reg_lte = tonumber(first_matching(replies, "AT+CEREG?", "+CEREG:"):match("^%d+,%s*(%d+)"))
	local reg_nr = tonumber(first_matching(replies, "AT+C5GREG?", "+C5GREG:"):match("^%d+,%s*(%d+)"))
	local ims_state, ims_capabilities = first_matching(replies, "AT+CIREG?", "+CIREG:"):match("^%d+,%s*([01])%s*,?%s*(%x*)")
	local ims_mask = tonumber(ims_capabilities or "", 16)
	local operator, act = first_matching(replies, "AT+COPS?", "+COPS:"):match('^%d+,%s*%d+,%s*"([^"]*)",%s*(%d+)')
	local plmn, tac, cell, band = serving(replies)
	if not plmn and operator and operator:match('^%d%d%d%d%d%d?$') then plmn = operator end
	operator = names[plmn] or (operator and operator ~= '' and operator) or plmn
	local nq,np,ns = first_matching(replies,'AT+CESQ','+CESQ:'):match('^%d+,%s*%d+,%s*%d+,%s*%d+,%s*%d+,%s*%d+,%s*(%d+),%s*(%d+),%s*(%d+)')
	nq,np,ns = tonumber(nq),tonumber(np),tonumber(ns)
	local rssi = tonumber(first_matching(replies, "AT+CSQ", "+CSQ:"):match("^(%d+)"))
	local _, _, _, _, rsrq, rsrp = first_matching(replies, "AT+CESQ", "+CESQ:"):match(
		"^(%d+),%s*(%d+),%s*(%d+),%s*(%d+),%s*(%d+),%s*(%d+)")
	rsrq, rsrp = tonumber(rsrq), tonumber(rsrp)

	local private = {
		ipv4 = address and (address.address .. "/" .. address.mask),
		gateway = gateway,
		ipv6 = address6 and (address6.address .. "/" .. address6.mask),
		ipv6_prefix = prefix6 and (prefix6.address .. "/" .. prefix6.mask),
		tac = tac, cell = cell,
	}
	local available = {}
	for key in pairs(private) do available[key] = true end
	local slot = active_slot(replies)
	local sim = first_matching(replies, 'AT+CPIN?', '+CPIN:')
	local no_number = false
	if preload then
		for field, command in pairs(identity_commands) do
			if field == 'imei' or (slot and sim == 'READY') then
				private[field] = identity_value(field, replies[command])
			end
		end
		if not private.phone and slot and sim == 'READY' and ims_state == '1' then
			private.phone = ims_phone(replies['AT+SPPAURI?'], private.imsi)
		end
		if not private.phone then
			for _, line in ipairs(replies['AT+CNUM'] or {}) do
				if line == 'OK' then no_number = true end
			end
		end
	end
	return {
		state = state,
		detected = detected,
		diagnostics = diag and (error == "busy" and "busy" or responding and "ready" or "unresponsive") or "missing",
		device = dhcp.l3_device or dhcp6.l3_device or wan.l3_device,
		available = available,
		private = preload and private or nil,
		no_number = no_number,
		ipv6_pending = wan.up and not address6,
		metric = dhcp.metric or wan.metric,
		vendor = responding and first(replies, "AT+CGMI") or nil,
		model = responding and first(replies, "AT+CGMM") or nil,
		temperature = responding and module_temperature(replies) or nil,
		revision = responding and first(replies, "AT+CGMR") or nil,
		sim = sim,
		sim_slot = slot,
		operator = operator, plmn = plmn, band = band,
		nr_rsrp = np and np <= 126 and np - 157 or nil,
		nr_rsrq = nq and nq <= 126 and nq / 2 - 43.5 or nil,
		nr_sinr = ns and ns <= 127 and ns / 2 - 23.5 or nil,
		access = access[tonumber(act) or -1] or (registered(reg_nr) and "5G NR" or nil),
		lte = reg_lte,
		nr = reg_nr,
		ims = tonumber(ims_state),
		ims_voice = ims_mask and ims_mask % 2 == 1,
		rssi = rssi and rssi <= 31 and (2 * rssi - 113) or nil,
		rsrp = rsrp and rsrp <= 97 and (rsrp - 141) or nil,
		rsrq = rsrq and rsrq <= 34 and (rsrq / 2 - 20) or nil
	}
end

-- Serialize cache fills so simultaneous tabs share the same AT batch. The
-- lock is separate from the modem lock and never held while writing HTTP.
local function snapshot(preload, force)
	local lock = nixio.open(cache .. '.lock', 'w', '600')
	if not lock then return collect(preload) end
	if not lock:lock('lock') then lock:close(); return collect(preload) end
	local raw = not force and fs.readfile(cache)
	local data = raw and json.parse(raw)
	if type(data) == 'table' and type(data.tick) == 'number' and
		(not preload or type(data.private) == 'table') then
		local age = nixio.sysinfo().uptime - data.tick
		if age >= 0 and age < ttl then
			lock:close()
			data.age = age
			return data
		end
	end
	data = collect(preload)
	if data.diagnostics == 'ready' then
		data.tick = nixio.sysinfo().uptime
		local tmp = cache .. '.new'
		local file = nixio.open(tmp, 'w', '600')
		if file then
			local body = json.stringify(data)
			local written = file:writeall(body)
			file:close()
			if written == #body then fs.rename(tmp, cache) else fs.unlink(tmp) end
		end
	end
	lock:close()
	return data
end

local function invalidate()
	local lock = nixio.open(cache .. '.lock', 'w', '600')
	if lock then lock:lock('lock') end
	fs.unlink(cache)
	if lock then lock:close() end
end

function M.status(uci, page, force)
	local manage = sim_write_access(uci)
	local preload = manage and (page == 'overview' or page == 'sim_info')
	local data = snapshot(preload, preload and force == true)
	data.tick = nil
	data.age = data.age or 0
	data.refresh_in = ttl - data.age
	data.pdptype = (uci:get('network', 'wwan', 'pdptype') or 'IP'):upper()
	data.ipv6_pending = data.ipv6_pending and data.pdptype ~= 'IP'
	data.apn = uci:get('network', 'wwan', 'apn')
	data.sim_can_switch = manage and data.diagnostics ~= 'missing'
	data.sim_pin_configured = (uci:get('network', 'wwan', 'pincode') or '') ~= ''
	if not preload then
		data.private, data.no_number = nil, nil
	elseif page == 'sim_info' then
		local p = data.private or {}
		data.private = {phone=p.phone, imsi=p.imsi, iccid=p.iccid}
	end
	send(data)
end

local groups = {
	at = { "AT" },
	sim = { "AT+GTDUALSIM?", "AT+CPIN?" },
	registration = { "AT+CEREG?", "AT+C5GREG?", "AT+COPS?" },
	voice = { "AT+CIREG?", "AT+CAVIMS?" },
	signal = { "AT+CSQ", "AT+CESQ" },
	radio = { "AT+CFUN?", "AT+GTRAT?", "AT+GTCCINFO?" },
	session = { "AT+CGCONTRDP", "AT+GTRNDIS?" },
	usb = { "AT+GTUSBMODE?" }
}

function M.diagnose()
	local group = http.formvalue("group")
	if not groups[group] then
		http.status(400, "Bad Request")
		send({ state = "invalid" })
		return
	end
	if not fs.access("/dev/phx-fm650-diag") then
		send({ state = "missing" })
		return
	end
	local replies, error = query(group)
	local commands = {}
	for _, command in ipairs(groups[group]) do
		table.insert(commands, { command = command, response = table.concat(replies[command] or {}, "\n") })
	end
	send({ state = error or (next(replies) and "ready" or "failed"), commands = commands })
end

local gateway
function M.select_sim(uci)
	local slot = http.formvalue("slot")
	if not sim_write_access(uci) then
		http.status(403, "Forbidden")
		return send({ state = "forbidden" })
	end
	if slot ~= "1" and slot ~= "2" then
		http.status(400, "Bad Request")
		return send({ state = "invalid" })
	end
	if (uci:get("network", "wwan", "pincode") or "") ~= "" then
		http.status(409, "Conflict")
		return send({ state = "pin_configured" })
	end
	if not fs.access("/dev/phx-fm650-diag") then
		http.status(503, "Service Unavailable")
		return send({ state = "missing" })
	end
	local changes = uci:changes("network")
	if not changes or next(changes) then
		http.status(409, "Conflict")
		return send({ state = "unsaved" })
	end

	local guard = gateway({op='switch', Slot=tonumber(slot)})
	if guard and guard.error then return send({error=guard.error}) end
	if not guard or not guard.ok then return send({state='busy'}) end
	-- Netifd owns the dial port and switches SIMs during NCM setup.
	if not uci:set("network", "wwan", "simslot", slot) then
		http.status(500, "Internal Server Error")
		return send({ state = "failed" })
	end
	if not uci:commit("network") then
		uci:revert("network")
		http.status(500, "Internal Server Error")
		return send({ state = "failed" })
	end
	local _, error = util.ubus("network", "reload", {})
	invalidate()
	if error then
		http.status(503, "Service Unavailable")
		return send({ state = "reload_failed" })
	end
	local wan = util.ubus("network.interface.wwan", "status", {}) or {}
	send({ state = wan.autostart == false and "saved" or "requested", slot = tonumber(slot) })
end

gateway = function(payload)
    local sock = require('nixio').socket('unix','stream')
    local json = require 'luci.jsonc'
    sock:setopt('socket','rcvtimeo',35)
    if not sock:connect('/var/run/phx-cellular.sock') then sock:close(); return nil end
    local data = (type(payload)=='string' and payload or json.stringify(payload)) .. '\n'
    if sock:send(data) ~= #data then sock:close(); return nil end
    local chunks = {}
    while true do
        local part = sock:recv(4096)
        if not part or #part == 0 then break end
        chunks[#chunks+1] = part
        if part:sub(-1) == '\n' then break end
    end
    sock:close()
    return json.parse(table.concat(chunks))
end

local function data_settings(uci, args)
    if args.op == 'data' then
        local status = util.ubus('network.interface.wwan', 'status', {}) or {}
        return send({apn=uci:get('network','wwan','apn') or '',
            pdp=uci:get('network','wwan','pdptype') or 'IP',
            metric=tonumber(uci:get('network','wwan','metric')) or 100,
            auto=uci:get('network','wwan','auto') ~= '0', up=status.up or false,
            device=status.l3_device or status.device, uptime=status.uptime or 0})
    end
    local changes=uci:changes('network')
    if not changes or next(changes) then return send({error='请先处理尚未应用的网络更改'}) end
    if args.op == 'saveData' then
        if type(args.apn)~='string' or #args.apn>100 or args.apn:find('[^A-Za-z0-9%.%-]') or
            (args.pdp~='IP' and args.pdp~='IPV6' and args.pdp~='IPV4V6') or
            type(args.metric)~='number' or args.metric<0 or args.metric>65535 or args.metric%1~=0 or type(args.auto)~='boolean' then
            return send({error='请检查 APN、地址类型和路由优先级'})
        end
    elseif args.Value~='up' and args.Value~='down' then return send({error='无效的网络操作'}) end
    local guard=gateway({op='switch'})
    if guard and guard.error then return send({error=guard.error}) end
    if not guard or not guard.ok then return send({error='通话中或线路繁忙，请稍后重试'}) end
    if args.op=='saveData' then
        local opts={pdptype=args.pdp,metric=tostring(args.metric),auto=args.auto and '1' or '0'}
        if args.apn=='' then uci:delete('network','wwan','apn') else opts.apn=args.apn end
        for k,v in pairs(opts) do
            if not uci:set('network','wwan',k,v) then uci:revert('network');return send({error='写入接口设置失败'}) end
        end
        if not uci:commit('network') then uci:revert('network');return send({error='保存接口设置失败'}) end
        local _,err=util.ubus('network','reload',{})
        if err then return send({error='网络设置已保存，重新加载失败'}) end
    else
        local _,err=util.ubus('network.interface.wwan',args.Value,{})
        if err then return send({error='蜂窝接口操作失败'}) end
    end
    invalidate()
    return send({ok=true})
end

function M.action(uci)
    if not M.enabled(uci) then
        http.status(403, 'Forbidden')
        return send({error='需要蜂窝模块和网络管理权限'})
    end
    local payload = http.formvalue('payload')
    if type(payload) ~= 'string' or #payload > 32768 then return send({error='请求无效'}) end
    local args = require('luci.jsonc').parse(payload)
    if type(args) ~= 'table' or args.op == 'switch' then return send({error='操作无效'}) end
    if args.op == 'overview' or args.op == 'sim_info' then return M.status(uci, args.op, args.force) end
    if not sim_write_access(uci) then
        http.status(403, 'Forbidden')
        return send({error='需要蜂窝模块和网络管理权限'})
    end
    if args.op=='data' or args.op=='saveData' or args.op=='connectData' then return data_settings(uci,args) end
    local result = gateway(payload)
    if args.op == 'at' or args.op == 'changeIMEI' or args.op == 'applyRadio' or args.op == 'lockCell' or args.op == 'unlockCell' then invalidate() end
    send(result or {error='蜂窝服务未就绪或响应超时'})
end

return M
