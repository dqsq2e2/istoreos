'use strict';
'require view';
'require poll';
'require request';

const base = L.url('admin', 'network', 'modem') + '/phx_';
const titles = {
	overview: '模块概览',
	sim: 'SIM 卡管理',
	data: '移动数据',
	radio: '网络锁定',
	sms: '短信',
	forward: '短信转发',
	sip: 'SIP 语音网关',
	terminal: 'AT 终端',
	traffic: '流量池',
};
const route = location.pathname.replace(/\/$/, '').split('/').pop();
const mode = Object.hasOwn(titles, route)
	? route
	: /diagnostics|modem_debug/.test(route)
		? 'terminal'
		: 'overview';
const css = `#phx-cellular{--accent:#078878;--edge:rgba(124,140,155,.23);line-height:1.6;font-size:14px;max-width:1280px;margin:auto}
#phx-cellular *{box-sizing:border-box}#phx-cellular .pc-flex{display:flex;align-items:center;gap:12px;flex-wrap:wrap}
#phx-cellular .pc-head{justify-content:space-between;margin:0 0 18px}#phx-cellular .pc-title{font-size:22px;font-weight:600}
#phx-cellular .pc-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(310px,100%),1fr));gap:16px}
#phx-cellular .pc-card{padding:20px 22px;margin:0 0 16px;border:1px solid var(--edge);border-radius:12px;box-shadow:none;min-width:0}
#phx-cellular .pc-grid .pc-card{margin:0}#phx-cellular .pc-sub{font-size:16px;font-weight:600;display:block;margin:0 0 12px}
#phx-cellular .pc-row{display:flex;justify-content:space-between;align-items:baseline;gap:18px;padding:10px 0;overflow-wrap:anywhere}
#phx-cellular .pc-row+.pc-row{border-top:1px solid var(--edge)}#phx-cellular .pc-row>span:first-child{flex-shrink:0;opacity:.76}#phx-cellular .pc-row>span:last-child{text-align:right}
#phx-cellular .pc-kpis{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:16px;margin-bottom:16px}
#phx-cellular .pc-kpi{background:rgba(15,161,142,.075);border-radius:12px;padding:18px 20px;min-width:0;overflow-wrap:anywhere}
#phx-cellular .pc-kpi b{display:block;font-size:21px;line-height:1.4;margin:5px 0;font-weight:600}#phx-cellular .pc-good{color:#099e88}
#phx-cellular small{font-size:13px;opacity:.76}#phx-cellular .pc-note{padding:9px 0;overflow-wrap:anywhere;white-space:pre-wrap}#phx-cellular .pc-error{color:#e25442}
#phx-cellular .pc-field{display:flex;flex-direction:column;gap:5px;margin:12px 0;max-width:560px;color:inherit}
#phx-cellular input:not([type=checkbox]),#phx-cellular textarea,#phx-cellular select{width:100%;max-width:100%;min-height:38px;border:1px solid var(--edge);border-radius:6px;padding:7px 10px;color:inherit}
#phx-cellular button{margin:0;min-height:35px;text-transform:none}#phx-cellular button:disabled{opacity:.5}#phx-cellular pre{white-space:pre-wrap;overflow-wrap:anywhere;max-height:450px;overflow:auto}
#phx-cellular .pc-message{padding:15px 0;border-top:1px solid var(--edge)}#phx-cellular progress{width:100%;accent-color:var(--accent)}
@media(max-width:850px){#phx-cellular .pc-kpis{grid-template-columns:repeat(2,minmax(0,1fr));gap:10px}#phx-cellular .pc-card,#phx-cellular .pc-kpi{padding:14px}#phx-cellular .pc-kpi b{font-size:18px}}`;
const extra = `
#phx-cellular .pc-at-send{display:grid;gap:10px;align-items:center;grid-template-columns:minmax(150px,22%) minmax(0,1fr) auto}
#phx-cellular .pc-at-send>*{min-width:0;height:40px;margin:0}
#phx-cellular .pc-at-send input,#phx-cellular pre.pc-at-log{font:14px/1.7 ui-monospace,Consolas,monospace}
#phx-cellular pre.pc-at-log{min-height:200px;padding:16px;border-radius:9px;background:#111d2b;color:#d7eee9;border:0;user-select:text;word-break:break-word}
@media(max-width:600px){#phx-cellular .pc-at-send{grid-template-columns:minmax(0,1fr) auto}#phx-cellular .pc-at-send select{grid-column:1/-1}}

#phx-cellular .pc-secret{display:flex;align-items:center;gap:8px;min-width:0;justify-content:flex-end;font-variant-numeric:tabular-nums}
#phx-cellular .pc-secret>span{min-width:0;overflow-wrap:anywhere;user-select:text}
#phx-cellular .pc-secret .pc-mask{letter-spacing:.35px;opacity:.85;user-select:none}
#phx-cellular .pc-row:has(.pc-secret){align-items:center;padding:5px 0}
#phx-cellular button.pc-edit-id{display:inline-grid;place-items:center;vertical-align:middle;width:30px;height:30px;min-height:30px;margin-left:4px;padding:0;border:none;border-radius:7px;box-shadow:none;background:transparent;color:var(--accent);cursor:pointer}
#phx-cellular button.pc-edit-id svg{width:16px;height:16px;stroke:currentColor;fill:none;stroke-width:1.9;stroke-linejoin:round;stroke-linecap:round}
#phx-cellular button.pc-edit-id:is(:hover,:focus-visible){background:var(--tint)}
#phx-cellular dialog.pc-imei{width:min(440px,94vw);margin:auto;border-radius:14px;border:1px solid var(--edge);padding:20px;color:inherit;background:Canvas;color:CanvasText;color-scheme:light dark;z-index:100}
#phx-cellular dialog.pc-imei::backdrop{background:rgba(15,23,42,.45)}
#phx-cellular .pc-sms-tools{margin-bottom:24px;gap:10px}
#phx-cellular .pc-sms-tools select{width:145px;height:40px}
#phx-cellular .pc-sms-tools .cbi-button{min-height:40px}
#phx-cellular .pc-sms-tools .cbi-button-remove{margin-left:auto;border:1px solid #df4455!important;background:transparent!important;color:#df4455!important}
#phx-cellular .pc-messenger{display:grid;grid-template-columns:28% minmax(0,1fr);padding:0;overflow:hidden;box-shadow:none}
#phx-cellular .pc-conversations{border-right:1px solid var(--edge);background:rgba(128,128,128,.035);min-width:0}
#phx-cellular .pc-sms-title{display:flex;min-width:0;height:50px;padding:0 18px;gap:8px;align-items:center;justify-content:space-between;border-bottom:1px solid var(--edge)}
#phx-cellular .pc-sms-title strong{white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
#phx-cellular .pc-threads{padding:8px;max-height:470px;overflow:auto}
#phx-cellular button.pc-thread{display:block;width:100%;text-align:left;padding:10px;box-shadow:none;background:transparent;color:inherit;border:none;border-radius:8px;cursor:pointer}
#phx-cellular button.pc-thread[aria-pressed=true],#phx-cellular button.pc-thread:hover{background:var(--tint)}
#phx-cellular .pc-thread>small{display:block;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
#phx-cellular .pc-chat{height:clamp(230px,30vh,410px);overflow:auto;padding:12px 18px}
#phx-cellular .pc-sms-empty{height:100%;display:flex;align-items:center;justify-content:center;gap:10px;text-align:center;flex-direction:column}
#phx-cellular .pc-sms-empty b{font-size:16px;font-weight:500}
#phx-cellular .pc-envelope{width:26px;height:20px;border:2px solid currentColor;opacity:.42;position:relative;display:block;border-radius:4px;margin-bottom:8px;overflow:hidden}
#phx-cellular .pc-envelope:before{content:'';width:17px;height:17px;position:absolute;top:-10px;left:2px;border:2px solid currentColor;transform:rotate(45deg)}
#phx-cellular .pc-bubble{width:fit-content;max-width:86%;white-space:pre-wrap;overflow-wrap:anywhere;padding:8px 12px;margin-bottom:12px;border-radius:10px;background:rgba(128,128,128,.09)}
#phx-cellular .pc-sent{margin-left:auto;background:var(--tint)}
#phx-cellular .pc-bubble .cbi-button{font-size:11px;min-height:22px;padding:2px 6px!important}
#phx-cellular .pc-editor{padding:0 18px 12px;border-top:1px solid var(--edge)}
#phx-cellular .pc-sms-fields{display:grid;gap:12px;grid-template-columns:minmax(0,1.75fr) minmax(0,1fr)}
#phx-cellular .pc-sms-fields label{min-width:0;font-size:13px}
#phx-cellular .pc-sms-send{align-items:flex-end;gap:10px;margin-bottom:6px}
#phx-cellular .pc-sms-send textarea{flex:1;min-width:0;margin:0}
#phx-cellular .pc-sms-send button{min-width:72px;min-height:40px;background:#5e72e4!important}
@media(max-width:760px){#phx-cellular .pc-messenger{grid-template-columns:minmax(0,1fr)}#phx-cellular .pc-conversations{border-right:none;border-bottom:1px solid var(--edge)}#phx-cellular .pc-threads{max-height:170px}#phx-cellular .pc-sms-tools{gap:7px;margin-bottom:14px}#phx-cellular .pc-sms-tools .cbi-button{padding:6px 9px!important}#phx-cellular .pc-sms-tools select{width:105px}#phx-cellular .pc-sms-fields{grid-template-columns:minmax(0,1fr) 118px;gap:8px}#phx-cellular .pc-editor{padding:0 10px 10px}#phx-cellular .pc-sms-send button{min-width:54px}#phx-cellular .pc-sms-title{padding:0 10px}}
#phx-cellular .pc-picker{width:100%;margin:0 0 16px;border:1px solid var(--edge);border-radius:14px;box-shadow:0 2px 5px rgba(22,46,60,.05);overflow:hidden;transition:border-color .18s}
#phx-cellular .pc-picker.pc-expanded{border-color:rgba(94,114,228,.45)}
#phx-cellular button.pc-sim-toggle{display:flex;align-items:center;gap:10px;width:100%;min-height:42px;margin:0;padding:9px 12px;border:0;border-radius:14px;box-shadow:none;background:transparent;color:inherit;font:inherit;font-size:12.8px;line-height:1.5;text-align:left;cursor:pointer}
#phx-cellular button.pc-sim-toggle:focus-visible{outline:2px solid #6376e8;outline-offset:-3px}
#phx-cellular .pc-sim-current{margin-left:auto;padding:2px 7px;border-radius:6px;background:rgba(128,128,128,.1);color:#5e72e4;font-size:11.52px;font-weight:600;line-height:1.5;white-space:nowrap}
#phx-cellular .pc-sim-arrow{display:grid;place-items:center;width:16px;height:16px;opacity:.6;transition:transform .2s}
#phx-cellular .pc-sim-arrow::before{content:'';width:6px;height:6px;border:solid currentColor;border-width:0 1.4px 1.4px 0;transform:translateY(-2px) rotate(45deg)}
#phx-cellular .pc-expanded .pc-sim-arrow{transform:rotate(180deg)}
#phx-cellular .pc-sim-panel{display:grid;grid-template-rows:0fr;visibility:hidden;transition:grid-template-rows .2s,visibility .2s}
#phx-cellular .pc-expanded .pc-sim-panel{grid-template-rows:1fr;visibility:visible}
#phx-cellular .pc-sim-clip{min-height:0;overflow:hidden}
#phx-cellular .pc-sim-options{display:flex;align-items:center;gap:8px 12px;flex-wrap:wrap;padding:0 12px 12px}
#phx-cellular .pc-sim-options select{width:100px;max-width:100%;height:40px;min-height:40px;margin:0;padding:8px 30px 8px 12px;border:1px solid var(--edge);border-radius:6px;color:inherit;font-size:13.6px;cursor:pointer}
#phx-cellular .pc-sim-options small{flex:1 1 178px;font-size:11.52px;line-height:1.5;opacity:.66}
@media(prefers-color-scheme:dark){#phx-cellular .pc-sim-current{color:#a6b4ff}}
@media(prefers-reduced-motion:reduce){#phx-cellular .pc-sim-panel,#phx-cellular .pc-sim-arrow{transition:none}}
#phx-cellular .pc-options{display:flex;gap:8px;flex-wrap:wrap}
#phx-cellular .pc-options button{border:1px solid var(--edge);border-radius:8px;min-width:52px;padding:6px 12px;font-weight:500;background:transparent;color:inherit;cursor:pointer;box-shadow:none}
#phx-cellular .pc-options button[aria-pressed=true]{background:#087e72;color:white;border-color:#087e72}
#phx-cellular .pc-options button:hover{border-color:#10af99}
#phx-cellular .pc-scroll{max-width:100%;overflow:auto}#phx-cellular .pc-scroll table{min-width:630px;white-space:nowrap}
@media(max-width:960px){
 #phx-cellular .pc-scroll :is(table,tbody){display:block;width:100%;min-width:0}
 #phx-cellular .pc-scroll thead{display:none}
 #phx-cellular .pc-scroll tr{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));padding:10px;margin:8px 0;gap:8px;border:1px solid var(--edge);border-radius:10px}
 #phx-cellular .pc-scroll tr td{display:flex;flex-direction:column;text-align:left;align-items:flex-start;padding:0;border:0;white-space:normal}
 #phx-cellular .pc-scroll td[data-label]:before{content:attr(data-label);font-size:12px;opacity:.7}
 #phx-cellular .pc-scroll td:last-child{justify-content:center}
}
#phx-cellular .pc-overview{align-items:stretch}
#phx-cellular .pc-overview .pc-row{min-height:44px;align-items:center;padding:4px 0;min-width:0;gap:12px}
#phx-cellular .pc-overview .pc-row>span:last-child{min-width:0}
@supports(grid-template-rows:subgrid){
 #phx-cellular .pc-overview>.pc-card{display:grid;grid-row:span 10;grid-template-rows:subgrid;row-gap:0;grid-template-columns:minmax(0,1fr)}
}
#phx-cellular button.pc-eye{flex:0 0 34px;display:grid;place-items:center;min-height:34px;border:0;box-shadow:none;border-radius:8px;background:transparent;color:inherit;cursor:pointer;padding:0}
#phx-cellular .pc-eye:is(:hover,:focus-visible,[aria-pressed=true]){background:var(--tint);color:#0a9b88}
#phx-cellular .pc-eye:focus-visible{outline:2px solid currentColor;outline-offset:1px}
#phx-cellular .pc-eye svg{width:19px;height:19px;display:block}

#phx-cellular .pc-usage{width:100%;border-collapse:collapse;font-size:13px}#phx-cellular .pc-usage td,#phx-cellular .pc-usage th{padding:10px 3px;text-align:right;word-break:normal;border-bottom:1px solid var(--edge)}#phx-cellular .pc-usage :is(td,th):first-child{text-align:left}#phx-cellular .pc-usage tr:nth-child(even){background:var(--tint)}#phx-cellular progress{height:9px;margin:12px 0}#phx-cellular textarea{resize:vertical;line-height:1.55}#phx-cellular .pc-card{overflow-wrap:anywhere}

#phx-cellular{--accent:#087e72;--tint:rgba(12,151,137,.08);--edge:rgba(128,147,160,.24);padding:4px 0 20px}
#phx-cellular [hidden]{display:none!important}#phx-cellular .pc-title{letter-spacing:.04em;font-size:23px}#phx-cellular .pc-head{background:#f1f5f9;color:#172033;border:1px solid rgba(71,85,105,.16);border-radius:10px;padding:12px 16px;margin:0 0 20px;min-height:62px}
#phx-cellular .pc-head small{color:#475569;opacity:1}
#phx-cellular .pc-call-route{display:inline-flex;align-items:center;flex-wrap:wrap;gap:6px;min-width:0}
#phx-cellular .pc-forward-grid{grid-template-columns:minmax(0,2fr) minmax(250px,1fr)}
#phx-cellular .pc-forward .pc-field{margin:0;color:inherit}
#phx-cellular .pc-forward .pc-stack{gap:14px}
#phx-cellular .pc-forward .pc-picker{margin:0}
#phx-cellular .pc-forward .pc-forward-section{padding-top:16px;border-top:1px solid var(--edge)}
#phx-cellular .pc-forward .pc-forward-address{display:grid;grid-template-columns:minmax(0,1fr) auto;gap:8px;align-items:end}
#phx-cellular .pc-forward .pc-forward-header{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1.4fr) auto;gap:8px;align-items:end}
#phx-cellular .pc-forward .pc-forward-header input{font-family:ui-monospace,Consolas,monospace}
#phx-cellular .pc-forward .pc-forward-value{display:grid;grid-template-columns:minmax(0,1fr) 34px;align-items:center;gap:4px}
#phx-cellular .pc-forward .pc-forward-header>.cbi-button{min-height:38px}
#phx-cellular .pc-forward .pc-forward-vars{gap:6px;margin-top:8px}
#phx-cellular .pc-forward .pc-forward-vars button{min-height:30px;padding:3px 8px!important}
#phx-cellular .pc-forward details>summary{cursor:pointer;font-weight:600;color:inherit}
#phx-cellular .pc-forward details[open]>summary{margin-bottom:14px}
#phx-cellular .pc-forward pre{margin:0}
@media(max-width:1000px){#phx-cellular .pc-forward-grid{grid-template-columns:minmax(0,1fr)}}
@media(max-width:420px){#phx-cellular .pc-forward .pc-forward-header{grid-template-columns:minmax(0,1fr) auto}#phx-cellular .pc-forward .pc-forward-header label:first-child{grid-column:1/-1}}
#phx-cellular .pc-head:before{content:'';width:5px;background:#16af96;border-radius:5px;align-self:stretch}#phx-cellular .pc-title{margin-right:auto}
#phx-cellular .pc-stack{display:grid;gap:16px;min-width:0;grid-template-columns:minmax(0,1fr)}#phx-cellular .pc-grid{align-items:start}#phx-cellular .pc-kpi{position:relative;overflow:hidden;border:1px solid var(--edge);background:linear-gradient(118deg,var(--tint),transparent)}
#phx-cellular .pc-kpi:before{content:'';position:absolute;width:10px;height:10px;border-radius:50%;top:20px;right:18px;background:var(--edge)}#phx-cellular .pc-kpi:has(.pc-good):before{background:#13aa86;box-shadow:0 0 0 4px var(--tint)}
#phx-cellular .pc-card{box-shadow:0 3px 14px rgba(22,46,60,.04)}#phx-cellular .pc-sub{padding-bottom:10px;border-bottom:1px solid var(--edge);letter-spacing:.04em}
#phx-cellular .pc-tabs,#phx-cellular .pc-footer,#phx-cellular .pc-banner{display:flex;align-items:center;gap:8px;flex-wrap:wrap;margin:14px 0}
#phx-cellular .pc-tabs{border-bottom:1px solid var(--edge);gap:16px}#phx-cellular .pc-tabs button{background:none;border:0;border-bottom:3px solid transparent;padding:8px 6px;color:inherit;cursor:pointer;font-size:14px}#phx-cellular .pc-tabs button.selected{color:#0a9b88;border-color:currentColor;font-weight:600}
#phx-cellular .pc-footer{justify-content:flex-end;padding:14px 0;border-top:1px solid var(--edge)}#phx-cellular .pc-between{justify-content:space-between}
#phx-cellular .pc-item{padding:16px 0;border-bottom:1px solid var(--edge);margin-bottom:12px}#phx-cellular .pc-form{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(152px,100%),1fr));gap:10px}
#phx-cellular .pc-field{max-width:none;font-weight:500}#phx-cellular .pc-field>*{min-width:0}#phx-cellular input[type=checkbox]{width:17px;height:17px;accent-color:#078878}
#phx-cellular .pc-pill{border-radius:20px;padding:4px 12px;font-size:13px;background:rgba(124,140,155,.11);overflow-wrap:anywhere}#phx-cellular .pc-on{color:#0a9b88;background:var(--tint)}
#phx-cellular .pc-endpoint{display:flex;flex-wrap:wrap;gap:8px;align-items:center;background:var(--tint);padding:14px;border-radius:8px}#phx-cellular .pc-endpoint strong{overflow-wrap:anywhere;flex:auto;font-size:16px}#phx-cellular .pc-endpoint small{width:100%}
#phx-cellular .cbi-button{padding:7px 14px!important;border-radius:7px!important;cursor:pointer}#phx-cellular .cbi-button-action{background:#087e72!important;border-color:#087e72!important;color:white!important}#phx-cellular .cbi-button-neutral{background:transparent!important;color:inherit!important;border:1px solid var(--edge)!important}#phx-cellular .cbi-button:hover{filter:brightness(1.12)}
#phx-cellular [role=status]{position:sticky;top:64px;z-index:5;background:#e6f9ef;color:#086d53;border-radius:7px;padding:12px 16px;margin-bottom:14px}#phx-cellular [role=status].pc-error{background:#fff0ec;color:#a43323}
#phx-cellular .pc-links{display:flex;flex-wrap:wrap;gap:10px;margin-top:16px}#phx-cellular .pc-links a{padding:8px 14px;border:1px solid var(--edge);border-radius:8px;color:#0a9b88}#phx-cellular .pc-links a:hover{background:var(--tint)}
@media(max-width:560px){#phx-cellular .pc-tabs{justify-content:space-between;gap:4px}#phx-cellular .pc-head small{font-size:11px}#phx-cellular .pc-title{font-size:19px}#phx-cellular .pc-kpi:before{right:12px;top:19px}#phx-cellular .pc-form{gap:0}#phx-cellular .pc-footer .cbi-button{width:100%}}`;
const txt = (s) => document.createTextNode(s == null || s === '' ? '—' : String(s));
const div = (cls, ...nodes) => E('div', { class: cls }, nodes);
const flex = (...nodes) => div('pc-flex', ...nodes);
const small = (s) => E('small', {}, txt(s));
const card = (title, ...nodes) =>
	div('cbi-section pc-card', E('strong', { class: 'pc-sub' }, txt(title)), ...nodes);
const row = (key, value) => div('pc-row', E('span', {}, txt(key)), E('span', {}, txt(value)));
const kpi = (key, value, detail, good) =>
	div('pc-kpi', small(key), E('b', { class: good ? 'pc-good' : '' }, txt(value)), small(detail));
const field = (name, input) => E('label', { class: 'pc-field' }, [txt(name), input]);
const input = (value = '', placeholder = '', type = 'text') =>
	E('input', { type, value, placeholder, autocomplete: 'off' });
const check = (value, label) => {
	const el = input('', '', 'checkbox');
	el.checked = !!value;
	return [el, E('label', { class: 'pc-flex' }, [el, txt(label)])];
};
const hint = E('div', { role: 'status', 'aria-live': 'polite' });
function notice(s, err = false) {
	hint.textContent = s;
	hint.className = 'pc-note ' + (err ? 'pc-error' : 'pc-good');
	hint.hidden = !s;
}
function button(title, fn, kind = 'action') {
	const b = E('button', { type: 'button', class: 'btn cbi-button cbi-button-' + kind }, txt(title));
	b.addEventListener('click', async () => {
		b.disabled = true;
		notice('');
		try {
			await fn();
		} catch (e) {
			notice(e.message, true);
		} finally {
			b.disabled = false;
		}
	});
	return b;
}
async function post(path, values) {
	const r = await request.post(
		base + path,
		new URLSearchParams({ token: L.env.token, ...values }).toString(),
		{ headers: { 'Content-Type': 'application/x-www-form-urlencoded' }, timeout: 132000 },
	);
	let data;
	try {
		data = r.json();
	} catch (e) {
		throw Error('请检查登录状态和蜂窝服务');
	}
	if (data.error) throw Error(data.error);
	return data;
}
const api = (op, args = {}) => post('action', { payload: JSON.stringify({ op, ...args }) });
const reg = (x) => ['未注册', '已注册', '搜索中', '注册被拒', '未知', '漫游注册'][x];
const unit = (n, u) => (n == null ? null : n + ' ' + u);
const slotLabel = (n) => (n === 1 || n === 2 ? 'SIM ' + (3 - n) : '未识别');
// Keep stored slot IDs stable and sort by the printed SIM number.
const simChoices = [[2, slotLabel(2)], [1, slotLabel(1)]];
const simState = (s) =>
	({
		READY: '就绪',
		'SIM FAILURE': '卡片故障',
		'SIM NOT INSERTED': '未插卡',
		'NOT READY': '未就绪',
		'SIM PIN': '需要 PIN 码',
		'SIM PUK': '需要 PUK 码',
		'NOT INSERTED': '未插卡',
	})[s] || s;
const wan = {
	addressed: '已连接',
	addressed6: '已连接',
	addressing: '获取地址中',
	disabled: '已停用',
	missing: '未检测到模块',
	connecting: '连接中',
	disconnected: '未连接',
};
// Full values live only in this view. Keep the collapsed DOM partially masked.
function masked(key, raw) {
	if (key === 'phone') {
		const cn = raw.match(/^(\+86)?(1\d{2})\d{4}(\d{4})$/);
		if (cn) return (cn[1] ? '+86 ' : '') + cn[2] + '****' + cn[3];
	}
	if (key === 'ipv4' || key === 'gateway')
		return raw.replace(/^(\d+\.\d+\.)\d+\.\d+/, '$1***.***');
	if (key === 'ipv6' || key === 'ipv6_prefix') {
		const [ip, prefix] = raw.split('/');
		return (ip.split(':')[0] || '0') + ':****:…' + (prefix ? '/' + prefix : '');
	}
	const left = raw.length >= 10 ? 3 : raw.length >= 4 ? 1 : 0;
	const right = raw.length >= 10 ? 4 : raw.length >= 5 ? 2 : raw.length >= 3 ? 1 : 0;
	return raw.slice(0, left) + '*'.repeat(Math.min(8, raw.length - left - right)) + raw.slice(raw.length - right);
}
function privacyEye(label, setVisible, timeout = 30000) {
	const eye = E('button', { type: 'button', class: 'pc-eye' });
	const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
	svg.setAttribute('viewBox', '0 0 24 24');
	svg.setAttribute('aria-hidden', 'true');
	const path = document.createElementNS(svg.namespaceURI, 'path');
	path.setAttribute('stroke', 'currentColor');
	path.setAttribute('stroke-width', '1.8');
	path.setAttribute('stroke-linecap', 'round');
	path.setAttribute('fill', 'none');
	svg.append(path);
	eye.append(svg);
	let timer;
	function paint(shown) {
		eye.title = (shown ? '隐藏' : '显示') + label;
		eye.setAttribute('aria-label', eye.title);
		eye.setAttribute('aria-pressed', String(shown));
		setVisible(shown);
		path.setAttribute('d', shown
			? 'M3 3l18 18M10 5.2Q11 5 12 5c6 0 10 7 10 7s-1 2-3 4M6 6.8A20 20 0 0 0 2 12s4 7 10 7q2.6 0 4.8-1.3M9.9 9.9a3 3 0 0 0 4.2 4.2'
			: 'M2 12s4-7 10-7 10 7 10 7-4 7-10 7S2 12 2 12ZM15 12a3 3 0 1 1-6 0 3 3 0 1 1 6 0Z');
	}
	function hide() {
		clearTimeout(timer);
		paint(false);
	}
	eye.addEventListener('click', () => {
		if (eye.getAttribute('aria-pressed') === 'true') return hide();
		paint(true);
		if (timeout) timer = setTimeout(hide, timeout);
	});
	hide();
	return { eye, hide };
}
function privateValue(label, key, raw) {
	const value = E('span');
	const { eye, hide } = privacyEye(label, shown => {
		value.className = shown ? '' : 'pc-mask';
		value.textContent = shown ? raw : masked(key, raw);
	});
	const node = E('span', { class: 'pc-secret' }, [value, eye]);
	return { node, hide };
}
function privateFields() {
	const rows = new Map();
	let current = '';
	function clear() {
		for (const item of rows.values()) item.hide();
		rows.clear();
	}
	function prepare(d) {
		const id = [d.sim_slot, d.sim, d.diagnostics, d.sim_can_switch, d.private?.iccid].join('/');
		if (id !== current) clear();
		current = id;
		return (label, key, available = d.available?.[key], fallback = '—') => {
			const raw = d.private?.[key];
			if (!available || !raw) {
				rows.get(key)?.hide();
				rows.delete(key);
				if (!available) return row(label, fallback);
				if (!d.sim_can_switch) return row(label, '••••••••');
				return row(label, key === 'phone' && d.no_number ? '暂未读到本机号码' : '暂不可用');
			}
			const previous = rows.get(key);
			if (previous?.raw === raw) return previous.node;
			previous?.hide();
			const secret = privateValue(label, key, raw);
			const node = div('pc-row', E('span', {}, txt(label)), secret.node);
			const hide = secret.hide;
			rows.set(key, { node, hide, raw });
			return node;
		};
	}
	function hideAll() {
		for (const item of rows.values()) item.hide();
	}
	window.addEventListener('pagehide', hideAll);
	document.addEventListener('visibilitychange', () => { if (document.hidden) hideAll(); });
	return { prepare, hideAll };
}
function dashboard(d, secret, refresh) {
	const imei = secret('IMEI', 'imei', d.diagnostics === 'ready');
	if (d.private?.imei && !imei.querySelector('.pc-edit-id')) {
		const edit = E('button', {type:'button',class:'pc-edit-id',title:'编辑 IMEI','aria-label':'编辑 IMEI'});
		const icon = document.createElementNS('http://www.w3.org/2000/svg','svg');
		icon.setAttribute('viewBox','0 0 24 24');
		icon.setAttribute('aria-hidden','true');
		const pen = document.createElementNS(icon.namespaceURI,'path');
		pen.setAttribute('d','M14 5l5 5M4 15L16.5 2.5a2.1 2.1 0 0 1 3 0l2 2a2.1 2.1 0 0 1 0 3L9 20l-6 1z');
		icon.append(pen);
		edit.append(icon);
		const previous = d.private.imei;
		edit.onclick = () => editIMEI(previous, refresh);
		imei.firstElementChild.append(edit);
	}
	const nr = d.nr_rsrp != null,
		power = nr ? d.nr_rsrp : d.rsrp;
	const strength =
		power == null
			? '等待测量'
			: power >= -85
				? '优'
				: power >= -95
					? '良好'
					: power >= -105
						? '一般'
						: '较弱';
	const badge = div(
		'pc-kpis',
		kpi('运营商', d.operator || '等待注册', d.access || '未驻网', !!d.operator),
		kpi('参考信号强度', unit(power, 'dBm'), (nr ? '5G' : 'LTE') + ' · ' + strength),
		kpi(
			'IMS 语音',
			d.ims_voice ? '已注册' : reg(d.ims),
			d.ims_voice ? '支持语音通话' : '等待语音服务',
			d.ims_voice,
		),
		kpi('当前 SIM 卡', slotLabel(d.sim_slot), simState(d.sim)),
	);
	const info = card(
		'蜂窝连接',
		row('连接状态', wan[d.state]),
		row('接口', d.device && 'wwan · ' + d.device),
		row('接入点', d.apn || '自动'),
		row('地址类型', d.pdptype),
		secret('IPv4 地址', 'ipv4'),
		secret('网关', 'gateway'),
		secret('IPv6 地址', 'ipv6', d.available?.ipv6, d.ipv6_pending ? '获取中' : '未分配'),
		secret('委派前缀', 'ipv6_prefix', d.available?.ipv6_prefix, '未分配'),
		row('路由优先级', d.metric),
	);
	const signal = card(
		'服务小区',
		row('网络编号', d.plmn),
		row('接入技术', d.access),
		secret('跟踪区码', 'tac'),
		secret('小区标识', 'cell'),
		row('频段', d.band),
		row('参考信号质量', unit(nr ? d.nr_rsrq : d.rsrq, 'dB')),
		row(nr ? '信噪比' : '接收信号强度', nr ? unit(d.nr_sinr, 'dB') : unit(d.rssi, 'dBm')),
		row('5G 注册', reg(d.nr)),
		row('LTE 注册', reg(d.lte)),
	);
	const hardware = card(
		'模块信息',
		secret('手机号', 'phone', d.sim === 'READY', 'SIM 卡未就绪'),
		row('厂商及型号', [/Fibocom/i.test(d.vendor) ? '广和通' : d.vendor, d.model].filter(Boolean).join(' · ')),
		row('模组温度', unit(d.temperature, '°C')),
		row('固件版本', d.revision),
		imei,
		secret('IMSI', 'imsi', d.sim === 'READY'),
		secret('ICCID', 'iccid', d.sim === 'READY'),
		row('诊断端口', d.diagnostics === 'ready' ? '正常' : '暂不可用'),
		row('SIM 状态', simState(d.sim)),
	);
	return div(
		'',
		badge,
		div('pc-grid pc-overview', info, signal, hardware),
		div(
			'pc-links',
			E('a', { href: L.url('admin', 'network', 'network') }, '配置网络接口 ↗'),
			...['sim', 'data', 'radio', 'sms', 'forward', 'sip', 'traffic'].map((key) =>
				E('a', { href: L.url('admin', 'cellular', key) }, txt(titles[key] + ' →')),
			),
		),
	);
}
function simPage(d, secret, hideAll, view, body) {
	const panel = view.panel || (view.panel = div(''));
	if (view.active !== d.sim_slot) {view.active = d.sim_slot;view.slot = d.sim_slot || 1;}
	function render(n) {
		const active = n === d.sim_slot;
		const b = button('切换到 ' + slotLabel(n), async () => {
			if (!confirm('切换 SIM 卡将短暂断开蜂窝网络，确定继续？')) return;
			hideAll();
			const a = await post('cellular_sim', { slot: n });
			const msg = {
				saved: '已保存，启动蜂窝接口后生效',
				requested: '已请求切换，正在等待重新注册（SIP 将自动暂停并恢复）',
				busy: '通话中或线路繁忙，请稍后重试',
				unsaved: '请先处理待应用的网络更改',
				pin_configured: '请先清除已保存的 PIN 码',
				reload_failed: '已保存，请重启蜂窝接口',
			};
			notice(msg[a.state] || '无法切换 SIM 卡', !['saved', 'requested'].includes(a.state));
		});
		b.disabled = !d.sim_can_switch || !d.sim_slot || d.sim_pin_configured;
		panel.replaceChildren(card(
			slotLabel(n) + (active ? ' · 当前使用' : ' · 未选用'),
			row('状态', active ? simState(d.sim) : '未选用'),
			active ? row('运营商', d.operator) : small('切换后读取此卡信息'),
			...(active ? [
				secret('手机号', 'phone', d.sim === 'READY', 'SIM 卡未就绪'),
				secret('IMSI', 'imsi', d.sim === 'READY'),
				secret('ICCID', 'iccid', d.sim === 'READY'),
			] : []),
			active ? row('语音服务', reg(d.ims)) : flex(b),
		));
	}
	view.render = render;
	if (!view.picker) {
		view.picker = simPicker(view.slot, n => { hideAll(); view.slot = n; view.render(n); });
		body.replaceChildren(view.picker, panel);
	}
	const sel = view.picker.querySelector('select');
	if (+sel.value !== view.slot) { sel.value = view.slot; syncSimLabel(sel); }
	render(view.slot);
}
function overview(root) {
	const privacy = privateFields(), view = { slot: 1 };
	const stamp = small('读取中…'),
		body = div('');
	let loading = false, timer, due = 0;
	const reload = button('刷新', () => { privacy.hideAll(); return refresh(true); }, 'neutral');
	async function refresh(force = false) {
		if (loading) return;
		clearTimeout(timer);
		loading = reload.disabled = true;
		let delay = 10000;
		try {
			const d = await api(mode === 'sim' ? 'sim_info' : 'overview', { force });
			delay = Math.max(1, d.refresh_in || 10) * 1000;
			if (d.diagnostics === 'busy') {
				stamp.textContent = '端口使用中，稍后更新';
				return;
			}
			const secret = privacy.prepare(d);
			if (mode === 'sim') simPage(d, secret, privacy.hideAll, view, body);
			else body.replaceChildren(dashboard(d, secret, () => refresh(true)));
			stamp.textContent = '更新于 ' + new Date(Date.now() - (d.age || 0) * 1000).toLocaleTimeString('zh-CN', { hour12: false });
		} catch (e) {
			privacy.hideAll();
			stamp.textContent = '状态读取失败，请重试';
		} finally {
			loading = reload.disabled = false;
			due = Date.now() + delay;
			timer = setTimeout(updateIfVisible, delay + 20);
		}
	}
	function updateIfVisible() {
		if (root.isConnected && !document.hidden && Date.now() >= due) refresh();
	}
	document.addEventListener('visibilitychange', updateIfVisible);
	root.append(flex(stamp, reload), body);
	body.style.marginTop = '14px';
	refresh();
}
function select(options, current) {
	const el = E(
		'select',
		{},
		options.map(([value, name]) => E('option', { value }, txt(name))),
	);
	if (current != null) el.value = current;
	return el;
}
const rateNames = {
	2: '仅 3G',
	3: '仅 4G',
	4: '4G / 3G',
	10: '自动',
	14: '仅 5G NR',
	16: '5G NR / 4G',
	20: '5G NR / 3G / 4G',
};
function mobileData(root, d) {
	const apn = input(d.apn, '留空自动获取'),
		pdp = select(
			[
				['IPV4V6', 'IPv4 + IPv6'],
				['IP', '仅 IPv4'],
				['IPV6', '仅 IPv6'],
			],
			d.pdp,
		),
		metric = input(d.metric, '0 至 65535', 'number'),
		[auto, enable] = check(d.auto, '开机自动连接'),
		state = div('');
	function update(v) {
		d = v;
		state.replaceChildren(
			row('蜂窝接口', 'wwan'),
			row('数据设备', v.device),
			row('连接状态', v.up ? '已连接' : '未连接'),
			row('在线时间', Math.floor(v.uptime / 3600) + ' 小时 ' + Math.floor((v.uptime % 3600) / 60) + ' 分钟'),
		);
	}
	const refresh = async () => update(await api('data'));
	const change = async (action) => {
		if (!confirm('操作会影响蜂窝数据连接。请确认当前可以通过有线网络或局域网管理设备。')) return;
		await api('connectData', { Value: action });
		notice('已请求' + (action === 'up' ? '连接' : '断开'));
		await refresh();
	};
	root.append(
		div(
			'pc-grid',
			card(
				'连接状态',
				state,
				flex(
					button('连接', () => change('up')),
					button('断开', () => change('down'), 'neutral'),
					button('刷新', refresh, 'neutral'),
				),
			),
			card(
				'蜂窝数据设置',
				enable,
				field('接入点名称（APN）', apn),
				field('地址类型', pdp),
				field('路由优先级', metric),
				note('数值越小，路由优先级越高。修改这些设置会重新加载网络。'),
				button('保存并应用', async () => {
					if (!confirm('确认保存并重新加载网络？')) return;
					await api('saveData', {
						apn: apn.value.trim(),
						pdp: pdp.value,
						metric: Number(metric.value),
						auto: auto.checked,
					});
					await refresh();
					notice('移动数据设置已保存');
				}),
			),
		),
	);
	update(d);
	poll.add(async () => {
		if (root.isConnected && !document.hidden) await refresh();
	}, 10);
}
function simPicker(value, onChange, label = '查看 / 控制 SIM') {
	const sel = select(simChoices, value);
	sel.onchange = () => onChange(+sel.value);
	return simControl(sel, label);
}
function syncSimLabel(sel) {
	const badge = sel.closest('.pc-picker').querySelector('.pc-sim-current');
	badge.textContent = sel.selectedOptions[0]?.textContent || '未选择';
}
function simControl(sel, label = '查看 / 控制 SIM', help = '仅切换查看与操作对象，不切换上网卡') {
	sel.setAttribute('aria-label', label);
	const id = 'pc-sim-panel-' + mode;
	const toggle = E('button', { type: 'button', class: 'pc-sim-toggle', 'aria-controls': id }, [
		txt(label), E('span', { class: 'pc-sim-current' }), E('span', { class: 'pc-sim-arrow', 'aria-hidden': 'true' }),
	]);
	const options = div('pc-sim-options', sel, ...(help ? [small(help)] : []));
	const panel = E('div', { id, class: 'pc-sim-panel' }, div('pc-sim-clip', options));
	const picker = div('pc-picker', toggle, panel);
	function expand(open) {
		picker.classList.toggle('pc-expanded', open);
		toggle.setAttribute('aria-expanded', String(open));
		panel.inert = !open;
	}
	toggle.addEventListener('click', () => expand(!picker.classList.contains('pc-expanded')));
	picker.addEventListener('keydown', (event) => {
		if (event.key === 'Escape' && !panel.inert) { expand(false); toggle.focus(); }
	});
	picker.addEventListener('change', () => syncSimLabel(sel));
	syncSimLabel(sel);
	expand(false);
	return picker;
}
function activeOnly(root, active, render) {
	const content = div(''), live = div('');
	let loaded = false;
	function draw(n) {
		content.replaceChildren();
		if (n === active) {
			content.append(live);
			if (!loaded) render(live, n);
			loaded = true;
			return;
		}
		content.append(card(slotLabel(n), note('当前使用 ' + slotLabel(active) + '。要操作此 SIM，请先在 SIM 管理中切换。'),
			E('a', { href: L.url('admin', 'cellular', 'sim') }, '前往 SIM 管理 →')));
	}
	root.replaceChildren(simPicker(active || 1, draw), content);
	draw(active || 1);
}
function radio(root, d, selectedSlot = d.state.Slot, expanded = false) {
	const s = d.state, panel = div(''), cells = div('');
	let slot = selectedSlot, dirty = false, inFlight = false;
	const picker = simPicker(slot, (n) => {
		if (inFlight || (dirty && !confirm('放弃当前未保存的网络设置？'))) {
			picker.querySelector('select').value = slot;
			return;
		}
		slot = n;
		draw();
	});
	async function action(op, args, question, success) {
		if (inFlight || (question && !confirm(question))) return;
		inFlight = true;
		root.inert = true;
		try {
			const result = await api(op, { Slot: slot, ...args });
			if (op !== 'radio' && result.state.Slot !== s.Slot && op !== 'saveRadio') throw Error('当前 SIM 已变化，请刷新');
			radio(root, result, slot, picker.classList.contains('pc-expanded'));
			notice(success);
		} finally { root.inert = false; inFlight = false; }
	}
	const summary = (a) => listOf(a).length ? a.join('、') : '自动';
	const cellName = (c) => `${c.RAT} ${c.Band || ''} · 频点 ${c.Channel}` + (c.PCI == null ? '' : ` · PCI ${c.PCI}`);
	const locks = listOf(s.Locks), allCells = listOf(s.Cells);
	function draw() {
		dirty = false;
		const active = slot === s.Slot, saved = d.plans[slot - 1];
		const hasPlan = !!saved.Mode;
		const base = hasPlan ? saved : active ? s.Current : { Mode: '10', IMS: true };
		const plan = { ...base, NR: [...listOf(base.NR)], LTE: [...listOf(base.LTE)] };
		const modes = div('pc-options'), summaries = div('pc-stack');
		const chooseMode = (k) => {
			plan.Mode = k;
			for (const b of modes.children) b.setAttribute('aria-pressed', String(b.dataset.value === k));
		};
		for (const k of ['10','16','3','14','20','4','2'].filter(k => s.Modes.includes(k))) {
			const b = E('button', { type: 'button', 'data-value': k }, txt(rateNames[k]));
			b.onclick = () => { chooseMode(k); dirty = true; };
			modes.append(b);
		}
		chooseMode(plan.Mode);
		const [ims, imsLabel] = check(plan.IMS, '允许 IMS 语音通话'), [auto, autoLabel] = check(plan.Auto, '启动服务或切换到此 SIM 时自动应用');
		function bandGroup(key, prefix) {
			const box = div('pc-options'), count = small('');
			function paint() {
				count.textContent = plan[key].length ? `已选 ${plan[key].length} / ${s[key].length}` : `自动 · 支持 ${s[key].length} 个`;
				for (const b of box.children) b.setAttribute('aria-pressed', String(plan[key].includes(+b.dataset.value)));
			}
			for (const n of s[key]) {
				const b = E('button', { type: 'button', 'data-value': n }, txt(prefix + n));
				b.onclick = () => {
					plan[key] = plan[key].includes(n) ? plan[key].filter(v => v !== n) : [...plan[key], n];
					if (plan[key].length === s[key].length) plan[key] = [];
					dirty = true; paint();
				};
				box.append(b);
			}
			paint();
			return div('pc-stack', div('pc-flex pc-between', E('b', {}, key + ' 频段'), count,
				button('恢复自动', () => { plan[key] = []; dirty = true; paint(); }, 'neutral')), box);
		}
		const refresh = button('刷新锁定状态', () => action('radio', { Force:true }, dirty ? '放弃未保存修改并刷新？' : '', '已重新读取模组'), 'neutral');
		const save = (apply) => {
			const Radio = { ...plan, IMS: ims.checked, Auto: auto.checked };
			return action(apply ? 'applyRadio' : 'saveRadio', { Radio }, apply ? `应用到 ${slotLabel(slot)} 将影响当前蜂窝连接和语音服务，确定继续？` : '', apply ? '设置已保存，模组回读一致' : '已保存到 ' + slotLabel(slot) + '，未改变当前网络');
		};
		if (active) {
			const current = s.Current;
			summaries.append(card('当前驻网', row('网络模式', rateNames[current.Mode]), row('IMS 语音', current.IMS ? '允许' : '关闭'),
				row('NR 频段', summary(current.NR)), row('LTE 频段', summary(current.LTE)),
				row('小区锁定', !s.CellSupported ? '无法读取' : locks.map(cellName).join(' / ') || '未锁定'),
				...allCells.filter(c => c.Serving).map(c => row('服务小区', cellName(c)))));
		} else summaries.append(card(slotLabel(slot), note('当前使用 ' + slotLabel(s.Slot) + '。可编辑此 SIM 的网络设置，查看配置不会切换网络。'),
			E('a', {href:L.url('admin','cellular','sim')}, '前往 SIM 管理 →')));
		const options = card('网络模式', modes, div('pc-note', imsLabel), autoLabel,
			note('FM650 使用统一的 IMS 语音开关。模组会保留制式、频段和语音设置。未启用自动应用时，换卡后可能沿用上一张卡的设置。'));
		const bands = card('频段锁定', div('pc-grid', bandGroup('NR','n'), bandGroup('LTE','B')),
			note('可多选。某一组留空时，该制式使用全部支持的频段。保存并应用会同时更新网络模式、语音和频段。'));
		const actions = div('pc-footer', small(hasPlan ? '正在编辑已保存的设置' : active ? '从当前网络设置开始编辑' : '尚未保存，使用默认值'),
			button('仅保存', () => save(false), 'neutral'));
		if (active) actions.append(button('保存并应用', () => save(true)));
		panel.replaceChildren(div('pc-flex pc-between pc-banner', tag('当前使用 ' + slotLabel(s.Slot),true), small(d.message || ''),refresh),
			div('pc-grid', summaries,options),bands,actions);
		cells.replaceChildren();
		if (!active) return;
		if (!s.CellSupported) {cells.append(note('模组未返回有效的小区锁定状态，暂时无法操作。'));return;}
		const change = (target) => {
			if (dirty) throw Error('请先保存网络设置或刷新后再操作小区');
			return action(target ? 'lockCell' : 'unlockCell', target ? {Cell:target} : {},
				(target ? '锁定 ' + cellName(target) : '解除全部小区和频点锁定') + ' 可能暂时断网，确定继续？', '锁定状态已回读确认');
		};
		const columns = ['类型','制式 / 频段','PCI','频点','RSRP','RSRQ','SINR','操作'];
		const body = E('tbody');
		for (const c of allCells) {
			const values = [c.Serving ? '服务' : '邻区',c.RAT + ' ' + (c.Band || ''),c.PCI,c.Channel,unit(c.RSRP,'dBm'),unit(c.RSRQ,'dB'),unit(c.SINR,'dB')];
			body.append(E('tr',{},[...values.map((v,i) => E('td',{'data-label':columns[i]},txt(v))), E('td',{},button(c.Serving ? '锁定当前小区' : '锁定', () => change(c),'neutral'))]));
		}
		const table = E('table',{class:'pc-usage'},[E('thead',{},E('tr',{},columns.map(v=>E('th',{},v)))),body]);
		const rat = select([['NR','5G NR'],['LTE','4G LTE']]), channel = input('', '十进制频点', 'number'), pci = input('', '留空仅锁频点','number');
		channel.min = pci.min = '0'; channel.max = '16777215'; channel.required = true;
		rat.onchange = () => {pci.max = rat.value === 'NR' ? '1007' : '503';}; rat.onchange();
		const unlock = button('解除锁定', () => change(null), 'neutral');unlock.disabled = !locks.length;
		cells.append(card('服务小区与邻区',allCells.length ? div('pc-scroll',table) : note('模组暂未上报小区。'),
			!allCells.some(c=>!c.Serving) ? note('当前未上报邻区，可刷新锁定状态重新读取。') : div(''),
			div('pc-form',field('制式',rat),field('频点',channel),field('PCI',pci)),
			flex(button('手动锁定', () => {
				if (!channel.reportValidity() || !pci.reportValidity()) return;
				return change({RAT:rat.value,Channel:+channel.value,PCI:pci.value === '' ? null : +pci.value});
			}),unlock),note('小区和频点锁定仅对当前模组临时生效。切换 SIM 前需先解除锁定。')));
	}
	panel.onchange = () => { dirty = true; };
	if (expanded) picker.querySelector('.pc-sim-toggle').click();
	root.replaceChildren(picker,panel,cells);
	draw();
}
function terminal(root, d) {
	const cmd = input('', '输入 AT 指令，例如 AT+CSQ');
	cmd.spellcheck = false;
	cmd.setAttribute('autocapitalize', 'off');
	cmd.setAttribute('aria-label', 'AT 指令');
	const preset = select([['', '常用指令'], ...d.queries.map(q => [q, q])], '');
	preset.setAttribute('aria-label', '常用指令');
	const out = E('pre', {class:'pc-at-log',role:'log','aria-live':'polite'}, '等待发送指令');
	const history = [];
	let cursor = 0, draft = '', lines = [];
	function append(text) {
		lines.push(text);
		if (lines.length > 50) lines.shift();
		out.textContent = lines.join('\n\n');
		out.scrollTop = out.scrollHeight;
	}
	const send = button('发送', async () => {
		const value = cmd.value.trim();
		if (!/^AT/i.test(value) || /[\x00-\x1f\x7f\u2028\u2029]/.test(value) || new TextEncoder().encode(value).length > 1024) {
			cmd.focus();
			throw Error('请输入以 AT 开头的单行指令，最长 1024 字节。');
		}
		if (!d.queries.includes(value.toUpperCase()) && !/^AT(?:I\d*|[+^][a-z0-9_]+=?\?)?$/i.test(value) &&
			!window.confirm('自定义指令将直接发送到模块，可能改变设置、断开网络或产生费用。确认发送？')) return;
		cmd.disabled = preset.disabled = true;
		send.textContent = '发送中…';
		if (history.at(-1) !== value) history.push(value);
		if (history.length > 50) history.shift();
		cursor = history.length;
		draft = '';
		const title = new Date().toLocaleTimeString('zh-CN', {hour12:false}) + '  › ' + value;
		try {
			const res = await api('at', {Value:value, Slot:d.activeSlot});
			append(title + '\n' + res.text);
			cmd.value = '';
		} catch (e) {
			append(title + '\n' + e.message);
		} finally {
			cmd.disabled = preset.disabled = false;
			send.textContent = '发送';
			cmd.focus();
		}
	});
	preset.onchange = () => {
		if (preset.value) cmd.value = preset.value;
		preset.value = '';
		cmd.focus();
	};
	cmd.onkeydown = ev => {
		if (ev.isComposing || send.disabled) return;
		if (ev.key === 'Enter') { ev.preventDefault(); if (!ev.repeat) send.click(); return; }
		if (!history.length || !['ArrowUp','ArrowDown'].includes(ev.key)) return;
		ev.preventDefault();
		if (cursor === history.length) draft = cmd.value;
		cursor = Math.max(0, Math.min(history.length, cursor + (ev.key === 'ArrowUp' ? -1 : 1)));
		cmd.value = history[cursor] ?? draft;
		cmd.setSelectionRange(cmd.value.length, cmd.value.length);
	};
	const clear = button('清空记录', () => {
		history.length = cursor = 0;
		lines = []; out.textContent = '等待发送指令'; draft = cmd.value = '';
	}, 'neutral');
	root.append(card('发送指令', div('pc-at-send', preset, cmd, send),
		note('回车发送，↑ ↓ 调用本页历史。写入指令可能导致网络中断或模块重启。')),
		card('终端记录', out, div('pc-flex pc-between', small('指令和响应仅保留在当前页面'), clear)));
}
async function messages(root) {
	const simOptions = simChoices;
	const filter = select([[0, '全部 SIM'], ...simOptions], 0);
	const sender = select([[0, '当前数据卡'], ...simOptions], 0);
	const number = input('', '号码，如 10086 或 +86…', 'tel');
	const text = E('textarea', { rows: 3, maxlength: 300, placeholder: '短信内容（Enter 发送，Shift+Enter 换行）', 'aria-label':'短信内容' });
	const search = input('', '搜索号码或短信', 'search');
	const threads = div('pc-threads'), history = div('pc-chat'), title = E('strong', {}, '新短信');
	const state = small(''), editor = div('pc-editor');
	let rows = [], selected = '', active = 0, pending = false;
	const key = m => m.slot + ':' + m.peer;
	const filtered = () => rows.filter(m => !+filter.value || +filter.value === m.slot);
	const withLock = async fn => {
		if (pending) return;
		pending = true;
		root.inert = true;
		try { await fn(); } finally { root.inert = false; pending = false; }
	};
	function openThread(m) {
		if (text.value && (number.value !== (m?.peer || '') || (m && +sender.value !== m.slot)) && !confirm('放弃未发送的草稿？')) return;
		if (!m || selected !== key(m)) text.value = '';
		selected = m ? key(m) : '';
		number.value = m?.peer || '';
		sender.value = String(m?.slot || +filter.value);
		draw();
		if (!m) number.focus();
	}
	function drawList() {
		const q = search.value.trim().toLowerCase();
		const groups = new Map();
		for (const m of filtered()) {
			if (q && !(m.peer + ' ' + m.content).toLowerCase().includes(q)) continue;
			groups.delete(key(m)); groups.set(key(m), m);
		}
		threads.replaceChildren();
		if (rows.length) threads.append(search);
		for (const [id, m] of [...groups].reverse()) {
			const b = E('button', {type:'button', class:'pc-thread', 'aria-pressed':String(selected === id)}, [
				div('pc-flex pc-between', E('b',{},txt(m.peer)), small(slotLabel(m.slot))), small(m.content),
			]);
			b.onclick = () => openThread(m);
			threads.append(b);
		}
		if (!groups.size) threads.append(note(q ? '没有匹配的会话' : '暂无会话'));
	}
	function draw() {
		drawList();
		const msgs = filtered().filter(m => key(m) === selected);
		title.textContent = msgs.length ? msgs[0].peer + ' · ' + slotLabel(msgs[0].slot) : '新短信';
		history.replaceChildren();
		if (!msgs.length) {
			history.append(div('pc-sms-empty', E('span',{class:'pc-envelope','aria-hidden':'true'}),
				E('b',{},filtered().length ? '选择会话' : '暂无短信'), small('选择会话查看短信，或填写收件人开始新短信。')));
		}
		for (const m of msgs) {
			const remove = button('删除', () => withLock(async () => {
				if (!confirm('从本地池删除这条记录？不会删除 SIM 卡内短信。')) return;
				load(await api('removeMessage', {Hash:m.id, Slot:m.slot}));
			}), 'neutral');
			history.append(div('pc-bubble' + (m.out ? ' pc-sent' : ''), div('',txt(m.content)), flex(small(m.time),remove)));
		}
		history.scrollTop = history.scrollHeight;
		const unavailable = (+sender.value || active) !== active || !active;
		send.disabled = unavailable;
		state.textContent = unavailable ? '该 SIM 未启用，请先在 SIM 管理中切换。' : '当前数据卡 · ' + slotLabel(active);
	}
	function load(data) {
		rows = listOf(data.rows);
		active = data.activeSlot;
		if (!filtered().some(m => key(m) === selected)) selected = '';
		draw();
	}
	const refresh = button('刷新', () => withLock(async () => load(await api('messages'))), 'neutral');
	const sync = button('从 SIM 同步', () => withLock(async () => {
		if (!active || (+filter.value && +filter.value !== active)) throw Error('请先在 SIM 管理中切换到要同步的 SIM。');
		if (!confirm('从 ' + slotLabel(active) + ' 读取短信并保存到本地池？未读短信可能被标为已读。')) return;
		const data = await api('syncMessages',{Slot:active});
		load(data); notice(`已同步，新增 ${data.added} 条短信`);
	}), 'neutral');
	const clear = button('清空本地池', () => withLock(async () => {
		if (!confirm('清空' + (+filter.value ? ' ' + slotLabel(+filter.value) + ' ' : '全部 SIM ') + '的本地短信记录？不会删除 SIM 卡内短信。')) return;
		load(await api('clearMessages',{Slot:+filter.value,Confirm:'clear'}));
	}), 'remove');
	const send = button('发送', () => withLock(async () => {
		const peer = number.value.trim(), slot = +sender.value || active;
		if (!/^\+?\d{3,15}$/.test(peer) || !text.value.trim()) throw Error('请检查收件人号码和短信内容');
		if (!slot || slot !== active) throw Error('请先在 SIM 管理中启用所选 SIM。');
		if (!confirm(`使用 ${slotLabel(slot)} 发送给 ${peer}？运营商可能按分段收费。`)) return;
		const result = await api('send',{Slot:slot,Number:peer,Text:text.value});
		text.value = '';
		if (result.warning) return notice(result.warning,true);
		if (+filter.value && +filter.value !== slot) filter.value = String(slot);
		selected = key({slot,peer});search.value = '';load(result);notice('模组已确认发送');
	}));
	filter.onchange = () => { selected = '';search.value='';if (!text.value) {number.value='';sender.value = filter.value;}draw(); };
	sender.onchange = draw;
	text.onkeydown = event => {
		if (event.key === 'Enter' && !event.shiftKey && !event.isComposing && event.keyCode !== 229) {
			event.preventDefault(); if (!event.repeat && !pending) send.click();
		}
	};
	search.oninput = () => {const pos=search.selectionStart; drawList();search.focus();search.setSelectionRange(pos,pos);};
	const compose = button('新建', () => openThread(null), 'neutral');
	const actions = div('pc-flex pc-sms-tools', E('label',{class:'pc-flex'},[txt('查看'), filter]),refresh,sync,clear);
	editor.append(div('pc-sms-fields',field('收件人',number),field('发送卡',sender)),div('pc-flex pc-sms-send',text,send),state);
	root.replaceChildren(actions,div('pc-card pc-messenger',
		div('pc-conversations',div('pc-sms-title',E('strong',{},'会话'),compose),threads),
		div('pc-conversation',div('pc-sms-title',title),history,editor)),
		note('选择发送卡不会切换移动数据卡。刷新只读取本地池，手动同步只读取当前 SIM。删除本地记录不会删除卡内短信。'));
	threads.append(note('加载中…'));
	await withLock(async () => load(await api('messages')));
}
function editIMEI(previous, refresh) {
	const dialog = E('dialog', {class:'pc-imei', 'aria-label':'修改模块串号'});
	const first = input('', '15 位 IMEI'), again = input('', '再次输入相同的 IMEI');
	for (const el of [first,again]) { el.inputMode = 'numeric'; el.maxLength = 15; el.autocomplete = 'off'; }
	const error = div('pc-error');
	const submit = button('确认修改', async () => {
		const v = first.value.trim();
		const sum = [...v].reduce((total,d,i) => {const n = +d * (i%2 ? 2 : 1); return total + (n>9 ? n-9 : n);},0);
		if (!/^\d{15}$/.test(v) || /^0+$/.test(v) || sum%10) {error.textContent='请输入校验位正确的 15 位 IMEI';return;}
		if (v !== again.value.trim()) {error.textContent='两次输入不一致';return;}
		if (v === previous) {error.textContent='新串号与当前串号相同';return;}
		if (!confirm('确认将此模块的 IMEI 修改为 ' + masked('imei',v) + '？此操作会写入模组并可能影响联网。')) return;
		dialog.inert = true;
		try {
			await api('changeIMEI',{Previous:previous,Value:v,Confirm:again.value.trim()});
			dialog.close(); notice('IMEI 已修改，模组回读一致'); await refresh();
		} catch (e) {error.textContent=e.message;} finally {dialog.inert=false;}
	});
	dialog.append(E('strong',{class:'pc-sub'},'修改模块串号'),row('当前 IMEI',masked('imei',previous)),
		note('仅使用依法分配给本模块的 IMEI。修改对两张 SIM 共用的模块生效，请先记录原串号。'),
		field('新 IMEI',first),field('确认 IMEI',again),error,div('pc-footer',button('取消',()=>dialog.close(),'neutral'),submit));
	dialog.oncancel = e => {if (dialog.inert) e.preventDefault();};
	dialog.onclose = () => {first.value=again.value='';dialog.remove();};
	document.getElementById('phx-cellular').append(dialog);dialog.showModal();
}
const listOf = (x) => (Array.isArray(x) ? x : []);
const tag = (text, good) => div('pc-pill ' + (good ? 'pc-on' : ''), txt(text));
const note = (s) => div('pc-note', small(s));
function tabs(entries, onChange) {
	const bar = div('pc-tabs'),
		panels = div('');
	const show = (i) => {
		entries.forEach(([name, el], n) => {
			bar.children[n].classList.toggle('selected', n === i);
			bar.children[n].setAttribute('aria-pressed', n === i ? 'true' : 'false');
			el.hidden = i !== n;
		});
		onChange(i);
	};
	entries.forEach(([name, el], i) => {
		bar.append(E('button', { type: 'button', click: () => show(i) }, txt(name)));
		panels.append(el);
	});
	show(0);
	return div('', bar, panels);
}
function forwarding(root, d) {
	const mode = select(
			[
				['shared', '两张 SIM 卡共用'],
				['split', '按 SIM 卡独立配置'],
			],
			d.independent ? 'split' : 'shared',
		),
		profile = select(
			simChoices,
			String(d.activeSlot || 1),
		),
		choose = simControl(profile, '配置 SIM', ''),
		panel = div(''),
		history = div(''),
		status = small('');
	let slot = 0,
		dirty = false,
		initial = d,
		maskHeaders = () => {};
	const readProfile = id => api('forward', { Slot: id, IncludeHeaders: true });
	document.addEventListener('visibilitychange', () => { if (document.hidden) maskHeaders(); });
	window.addEventListener('pagehide', () => maskHeaders());
	const multi = (v, rows = 3, placeholder = '') => {
		const t = E('textarea', { rows, placeholder, spellcheck: 'false', autocomplete: 'off' });
		t.value = v || '';
		return t;
	};
	const channels = [
		['webhook', 'Webhook'],
		['dingtalk', '钉钉机器人（支持加签）'],
		['smtp', '邮件 SMTP'],
		['sms', '本机短信'],
		['both', '短信 + Webhook'],
	];
	function showStatus(x) {
		initial = x;
		choose.hidden = mode.value === 'shared';
		const rows = listOf(x.history);
		status.textContent = x.status || '';
		status.hidden = !x.status;
		history.replaceChildren(
			...rows.map((r) =>
				row(
					new Date(r.Time * 1000).toLocaleString('zh-CN'),
					`${r.Test ? '测试' : '转发'} · ${slotLabel(r.Slot)} · ${r.Result}`,
				),
			),
		);
		if (!rows.length) history.append(note('暂无投递记录'));
	}
	function draw(x) {
		const f = x.config,
			[on, enable] = check(f.Enabled, '启用当前配置'),
			channel = select(channels, f.Channel || 'webhook'),
			lang = select(
				[
					['zh', '简体中文'],
					['en', 'English'],
					['tr', 'Türkçe'],
				],
				f.Lang,
			),
			device = input(f.Device, 'PHX-R3588'),
			target = multi(f.Target, 2, '每行一个，最多 3 个'),
			sender = input(f.Sender, '留空匹配所有号码'),
			keyword = input(f.Keyword, '留空匹配全部内容'),
			blackNum = multi(f.BlockNumbers, 3, '每行一个，最多 64 个'),
			blackText = multi(f.BlockWords, 3, '每行一个，最多 32 个');
		const method = select(
				[
					['POST', 'POST'],
					['GET', 'GET'],
				],
				f.Method,
			),
			format = select(
				[
					['application/json', 'JSON'],
					['application/x-www-form-urlencoded', '表单 URL 编码'],
					['text/plain', '纯文本'],
				],
				f.Format,
			),
			body = multi(f.Body || (f.Format === 'application/json' ? x.defaultBody : ''), 8),
			expect = input(f.Expect, '例如 errcode=0 或 ok=true'),
			timeout = input(f.Timeout || 5, '1 至 120 秒', 'number');
		function settingChoice(saved, keep, edit = '替换', remove = '删除') {
			return select([['keep', keep], ['edit', edit], ['remove', remove]], saved ? 'keep' : 'edit');
		}
		function credential(name, saved, placeholder, keep = '保留已保存的值', reveal = false) {
			const entry = input('', placeholder, 'password'),
				choice = settingChoice(saved, keep),
				choiceField = field(name, choice),
				entryField = field(saved ? '新' + name : name, entry);
			let editable = entryField;
			if (reveal) {
				const show = button('显示', () => {
					const masked = entry.type === 'password';
					entry.type = masked ? 'text' : 'password';
					show.textContent = masked ? '隐藏' : '显示';
				}, 'neutral');
				show.setAttribute('aria-label', '显示或隐藏输入的地址');
				editable = div('pc-forward-address', entryField, show);
			}
			const syncChoice = (canKeep = true) => {
				choiceField.hidden = !saved || !canKeep;
				editable.hidden = saved && canKeep && choice.value !== 'edit';
			};
			const node = div('pc-stack', choiceField, editable);
			choice.onchange = () => {
				dirty = true;
				sync();
				if (choice.value === 'edit') entry.focus();
			};
			return {
				node, entry, choice, syncChoice,
				value: (required = false) => {
					if (editable.hidden) return '';
					if (required && !choiceField.hidden && choice.value === 'edit' && !entry.value.trim())
						throw Error(`请填写新${name}`);
					return entry.value;
				},
				removed: () => !choiceField.hidden && choice.value === 'remove',
			};
		}
		const url = credential('Webhook 地址', x.hasURL, 'https://example.com/sms',
				x.host ? '保留 · ' + x.host : '保留已保存的地址', true),
			token = credential('Bearer 令牌', x.hasToken, '令牌'),
			secret = credential('钉钉加签密钥', x.hasSecret, '加签密钥'),
			headerRows = div('pc-stack');
		const limit = 16, originalHeaders = [], newHeaders = [];
		let headers = originalHeaders;
		maskHeaders();
		maskHeaders = () => [...originalHeaders, ...newHeaders].forEach(row => row.hide());
		const addHeader = button('添加请求头', () => addHeaderRow(true), 'neutral');
		function renderHeaders() {
			headerRows.replaceChildren(...headers.map(row => row.line));
			addHeader.hidden = headers.length >= limit;
		}
		function addHeaderRow(focus = false, key = '', data = '') {
			if (headers.length >= limit) return;
			const list = headers, name = input('', 'X-API-Key'), value = input('', '', 'password');
			name.value = key;
			value.value = data;
			name.spellcheck = false;
			value.spellcheck = false;
			value.setAttribute('aria-label', '值');
			const { eye, hide } = privacyEye('请求头值', shown => { value.type = shown ? 'text' : 'password'; }, 0);
			const remove = button('移除', () => {
				list.splice(list.indexOf(item), 1);
				line.remove();
				addHeader.hidden = false;
				dirty = true;
				resetTest();
				(headers.at(-1)?.name || addHeader).focus();
			}, 'neutral');
			remove.setAttribute('aria-label', '移除此请求头');
			const valueField = div('pc-field', E('span', {}, '值'), div('pc-forward-value', value, eye));
			const line = div('pc-forward-header', field('名称', name), valueField, remove);
			const item = { name, value, line, hide };
			list.push(item);
			headerRows.append(line);
			addHeader.hidden = list.length >= limit;
			if (focus) {
				dirty = true;
				name.focus();
			}
		}
		const headerEditor = div('pc-stack', headerRows, flex(addHeader));
		const requestHeaders = E('section', { class: 'pc-stack pc-forward-section', 'aria-label': '附加请求头' }, [
			E('strong', {}, '附加请求头'), headerEditor,
		]);
		for (const line of (x.headers || '').split(/\r?\n/)) {
			const colon = line.indexOf(':');
			if (colon > 0) addHeaderRow(false, line.slice(0, colon), line.slice(colon + 1).trim());
		}
		function headerText() {
			const entries = [];
			for (const { name, value } of headers) {
				const key = name.value.trim(), data = value.value.trim();
				if (!key && !data) continue;
				if (!key || !data) throw Error('请填写请求头的名称和值');
				entries.push(`${key}: ${data}`);
			}
			return entries.join('\n');
		}
		const mailHost = input(f.MailHost, 'smtp.example.com'),
			mailPort = select(
				[
					['465', '465 · TLS'],
					['587', '587 · STARTTLS'],
				],
				f.MailPort || 465,
			),
			mailFrom = input(f.MailFrom, '发件邮箱'),
			mailTo = input(f.MailTo, '收件邮箱'),
			mailPass = credential('邮箱授权码', x.hasMailPass, '邮箱授权码');
		const preset = select([
				['', '自定义'],
				['json', 'JSON Webhook'],
				['bark', 'Bark'],
				['pushplus', 'PushPlus'],
				['serverchan', 'ServerChan'],
				['telegram', 'Telegram'],
				['wecom', '企业微信'],
				['dingtalk', '钉钉 Webhook'],
			]),
			preview = E('pre', { 'aria-live': 'polite', hidden: true }),
			result = div('pc-note');
		result.setAttribute('aria-live', 'polite');
		result.hidden = true;
		function applyPreset(name) {
			if (!name) return;
			const title = lang.value === 'zh' ? '短信 {from}' : 'SMS {from}',
				content = '{text}\n{time} · {sim} · {device}',
				text = title + '\n' + content;
			const presets = {
				json: [
					'',
					{
						from: '{from}',
						text: '{text}',
						time: '{time}',
						sim: '{sim}',
						device: '{device}',
						kind: '{kind}',
					},
				],
				bark: [
					'https://api.day.app/push',
					{ device_key: 'YOUR_KEY', title, body: content, group: 'SMS' },
					'code=200',
				],
				pushplus: [
					'https://www.pushplus.plus/send',
					{ token: 'YOUR_TOKEN', title, content, template: 'txt' },
					'code=200',
				],
				serverchan: [
					'https://sctapi.ftqq.com/YOUR_SENDKEY.send',
					'title={from}&desp={text}%0A{time}%20{sim}',
					'code=0',
				],
				telegram: [
					'https://api.telegram.org/botYOUR_TOKEN/sendMessage',
					{ chat_id: 'YOUR_CHAT_ID', text },
					'ok=true',
				],
				wecom: [
					'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=YOUR_KEY',
					{ msgtype: 'text', text: { content: text } },
					'errcode=0',
				],
				dingtalk: [
					'https://oapi.dingtalk.com/robot/send?access_token=YOUR_TOKEN',
					{ msgtype: 'text', text: { content: text } },
					'errcode=0',
				],
			};
			const [addr, data, rule] = presets[name];
			if (addr) {
				url.choice.value = 'edit';
				url.entry.value = addr;
				token.entry.value = secret.entry.value = '';
				token.choice.value = secret.choice.value = 'keep';
			}
			method.value = 'POST';
			format.value = typeof data === 'string' ? 'application/x-www-form-urlencoded' : 'application/json';
			body.value = typeof data === 'string' ? data : JSON.stringify(data, null, 2);
			expect.value = rule || '';
			dirty = true;
			sync();
		}
		const varBar = div('pc-flex pc-forward-vars',
			...[
				['from', '发送号码'],
				['text', '短信正文'],
				['time', '短信时间'],
				['sim', '接收短信的 SIM 卡'],
				['device', '设备备注'],
				['kind', '消息类型'],
				['id', '消息指纹'],
			].map(([key, name]) => {
				const b = button(
					'{' + key + '}',
					() => {
						const field = method.value === 'GET' ? url.entry : body;
						field.focus();
						field.setRangeText('{' + key + '}', field.selectionStart, field.selectionEnd, 'end');
						dirty = true;
						resetTest();
					},
					'neutral',
				);
				b.title = name;
				return b;
			}),
		);
		const getVars = div(''), postVars = div(''),
			payload = div('pc-forward-section', field('正文模板', body), postVars),
			formatField = field('正文格式', format),
			out = card('短信接收号码', field('收件号码', target)),
			timeoutField = field('超时（秒）', timeout),
			hookAuth = div('pc-stack', token.node, secret.node),
			hook = card('Webhook 请求', div('pc-stack',
				div('pc-form', field('推送预设', preset), field('请求方法', method), formatField),
				div('', url.node, getVars),
				payload,
				requestHeaders,
				E('details', { class: 'pc-forward-section' }, [
					E('summary', {}, '认证与响应'),
					div('pc-stack', hookAuth, field('成功响应条件', expect)),
				]),
			)),
			mail = card('邮件服务器', div('pc-stack',
				div('pc-form', field('SMTP 服务器', mailHost), field('端口', mailPort)),
				div('pc-form', field('发件邮箱', mailFrom), field('收件邮箱', mailTo)),
				mailPass.node,
			));
		function draft(previewOnly = false) {
			if (
				timeout.value === '' ||
				+timeout.value < 1 ||
				+timeout.value > 120 ||
				!Number.isInteger(+timeout.value)
			)
				throw Error('请求超时应为 1 至 120 秒');
			const webhook = !previewOnly && !hook.hidden && !url.removed();
			const headerDraft = webhook ? headerText() : '';
			return {
				Slot: slot,
				Independent: mode.value === 'split',
				Forward: {
					Enabled: on.checked,
					Channel: channel.value,
					Lang: lang.value,
					Device: device.value.trim(),
					Sender: sender.value.trim(),
					Keyword: keyword.value,
					Target: target.value.trim(),
					BlockNumbers: blackNum.value.trim(),
					BlockWords: blackText.value.trim(),
					URL: url.value(webhook).trim(),
					Token: token.value(webhook).trim(),
					Secret: secret.value(webhook && !secret.node.hidden).trim(),
					Headers: headerDraft,
					Body: body.value,
					Format: format.value,
					Method: method.value,
					Expect: expect.value.trim(),
					Timeout: Number(timeout.value),
					Clear: url.removed(),
					ClearToken: token.removed(),
					ClearHeaders: webhook && !headerDraft && typeof x.headers === 'string',
					ClearSecret: secret.removed(),
					MailHost: mailHost.value.trim(),
					MailPort: Number(mailPort.value),
					MailFrom: mailFrom.value.trim(),
					MailTo: mailTo.value.trim(),
					MailPass: mailPass.value(!previewOnly && !mail.hidden),
					ClearMail: mailPass.removed(),
				},
			};
		}
		const checkBody = button(
				'预览请求体',
				async () => {
					preview.textContent = (await api('previewForward', draft(true))).body || '无请求体';
					preview.hidden = false;
				},
				'neutral',
			),
			test = button(
				'发送测试',
				async () => {
					const config = draft();
					const dest = channel.value === 'smtp' ? mailTo.value : url.value() || (!url.removed() && x.hasURL);
					if (!dest) throw Error('请填写接收地址');
					result.className = 'pc-note';
					result.hidden = false;
					result.textContent = '正在发送…';
					try {
						let v = await api('testForward', config);
						while (v.pending && root.isConnected) {
							await new Promise((resolve) => setTimeout(resolve, 1200));
							v = await api('forwardTestStatus', { Value: v.pending });
						}
						if (!root.isConnected) return;
						result.textContent = v.result;
						result.className = 'pc-note ' + (v.success ? 'pc-good' : 'pc-error');
						await refresh();
					} catch (e) {
						result.textContent = e.message;
						result.className = 'pc-note pc-error';
					}
				},
				'neutral',
			);
		const testCard = card('测试发送', div('pc-stack', flex(test, checkBody), preview, result)),
			template = E('details', { class: 'pc-forward-section' }, [
				E('summary', {}, '消息模板'),
				div('pc-form', field('模板语言', lang), field('设备备注', device)),
			]);
		function resetTest() {
			preview.hidden = result.hidden = true;
		}
		function sync() {
			const ch = channel.value,
				get = method.value === 'GET',
				varTarget = get ? getVars : postVars;
			url.syncChoice();
			const keepingURL = !url.value().trim() && !url.removed(),
				mailScope = mailHost.value.trim() === f.MailHost && mailFrom.value.trim() === f.MailFrom;
			token.syncChoice(keepingURL);
			secret.syncChoice(keepingURL);
			mailPass.syncChoice(mailScope);
			hookAuth.hidden = requestHeaders.hidden = url.removed();
			const nextHeaders = keepingURL ? originalHeaders : newHeaders;
			if (headers !== nextHeaders) {
				maskHeaders();
				headers = nextHeaders;
				renderHeaders();
			}
			secret.node.hidden = ch !== 'dingtalk';
			hook.hidden = ch === 'sms' || ch === 'smtp';
			out.hidden = !['sms', 'both'].includes(ch);
			mail.hidden = ch !== 'smtp';
			formatField.hidden = payload.hidden = get;
			getVars.hidden = !get || (x.hasURL && url.choice.value !== 'edit');
			if (varBar.parentElement !== varTarget) varTarget.append(varBar);
			template.hidden = testCard.hidden = timeoutField.hidden = ch === 'sms';
			checkBody.hidden = hook.hidden || payload.hidden;
			resetTest();
		}
		channel.onchange = () => {
			if (channel.value === 'dingtalk' && !x.hasURL && !url.value()) {
				preset.value = 'dingtalk';
				applyPreset('dingtalk');
			}
			sync();
		};
		preset.onchange = () => applyPreset(preset.value);
		method.onchange = sync;
		url.entry.oninput = mailHost.oninput = mailFrom.oninput = sync;
		const save = button('保存设置', async () => {
			await api('saveForward', draft());
			dirty = false;
			draw(await readProfile(slot));
			notice('转发设置已保存');
		});
		panel.replaceChildren(
			div(
				'pc-grid pc-forward-grid',
				div('pc-stack',
					card('转发设置', div('pc-stack',
						enable,
						div('pc-form', field('转发方式', channel), timeoutField),
						template,
					)),
					hook, mail, out,
				),
				div(
					'pc-stack',
					testCard,
					E('details', { class: 'cbi-section pc-card' }, [
						E('summary', {}, '筛选规则'),
						div('pc-stack',
							field('来源号码', sender), field('内容包含', keyword),
							field('号码黑名单', blackNum), field('关键词黑名单', blackText),
						),
					]),
				),
			),
			div('pc-footer', save),
		);
		panel.oninput = () => {
			dirty = true;
			resetTest();
		};
		sync();
		showStatus(x);
	}
	async function refresh() {
		const id = slot,
			x = await api('forward', { Slot: id });
		if (slot === id) showStatus(x);
	}
	async function switchProfile(next) {
		const restore = () => {
			profile.value = String(slot || initial.activeSlot || 1);
			mode.value = slot ? 'split' : 'shared';
			choose.hidden = !slot;
			syncSimLabel(profile);
		};
		if (dirty && !confirm('放弃当前配置的未保存修改？')) {
			restore();
			return;
		}
		try {
			profile.disabled = mode.disabled = true;
			const x = await readProfile(next);
			slot = next;
			restore();
			dirty = false;
			draw(x);
		} catch (e) {
			restore();
			notice(e.message, true);
		} finally {profile.disabled = mode.disabled = false;}
	}
	mode.onchange = () => switchProfile(mode.value === 'split' ? initial.activeSlot || 1 : 0);
	profile.onchange = () => switchProfile(Number(profile.value));
	root.classList.add('pc-forward');
	root.append(
		div('cbi-section pc-card pc-stack', field('配置范围', mode), choose),
		panel,
		card(
			'投递记录', history,
			div('pc-flex pc-between', status, button(
				'清空投递记录',
				async () => {
					if (confirm('清空投递记录？')) {
						await api('clearDeliveries');
						await refresh();
					}
				},
				'remove',
			)),
		),
	);
	draw(d);
	if (d.independent) switchProfile(d.activeSlot || 1);
	poll.add(async () => {
		if (root.isConnected && !document.hidden) await refresh();
	}, 10);
}
function callNotifyPanel(root, x) {
	const f = x.config, [enabled, toggle] = check(f.Enabled, '启用呼叫通知');
	const interval = input(f.Interval, '', 'number'), timeout = input(f.Timeout, '', 'number');
	const choices = (title, values, options) => {
		const group = E('div', { class: 'pc-flex', role: 'group', 'aria-label': title });
		const boxes = options.map(([key, label]) => {
			const [box, item] = check(values.includes(key), label);
			group.append(item);
			return [key, box];
		});
		return { node: div('pc-field', E('strong', {}, title), group),
			selected: () => boxes.filter(([, box]) => box.checked).map(([key]) => key) };
	};
	const directions = choices('呼叫方向', f.Directions ?? ['inbound', 'outbound', 'internal'], [
		['inbound', '蜂窝来电'], ['outbound', '蜂窝外呼'], ['internal', '分机互拨'],
	]);
	const events = choices('通知时机', f.Events ?? ['ringing'], [
		['ringing', '振铃中'], ['answered', '已接通'], ['missed', '未接通'], ['ended', '通话结束'], ['blocked', '规则拦截'],
	]);
	const delay = input(f.Delay || 0, '', 'number');
	const repeat = select([['once', '只通知一次'], ['repeat', '重复通知']], f.Once ? 'once' : 'repeat');
	const intervalField = field('重复间隔（秒）', interval);
	const timing = div('pc-form', field('振铃提醒', repeat), field('首次延迟（秒）', delay), intervalField);
	for (const [el, min, max] of [[delay, 0, 120], [interval, 1, 120], [timeout, 1, 30]]) {
		el.min = min;
		el.max = max;
	}
	const url = input('', 'https://example.com/calls', 'password');
	url.value = f.URL || '';
	url.setAttribute('aria-label', 'Webhook 地址');
	const urlEye = privacyEye('Webhook 地址', show => { url.type = show ? 'text' : 'password'; }, 0);
	const method = select([['POST', 'POST'], ['GET', 'GET']], f.Method);
	const format = select([['application/json', 'JSON'], ['text/plain', '纯文本'], ['application/x-www-form-urlencoded', '表单']], f.Format);
	const body = E('textarea', { rows: 8, spellcheck: 'false' });
	body.value = f.Body || (f.Format === 'application/json' ? x.defaultBody : '');
	const expect = input(f.Expect, '例如 code=0');
	const headers = div('pc-stack'), rows = [];
	const add = button('添加请求头', () => makeRow('', '', true), 'neutral');
	function makeRow(key, data, focus) {
		const name = input(key, 'X-API-Key'), value = input('', '', 'password');
		value.value = data;
		name.spellcheck = value.spellcheck = false;
		value.setAttribute('aria-label', '值');
		const { eye, hide } = privacyEye('请求头值', show => { value.type = show ? 'text' : 'password'; }, 0);
		const remove = button('移除', () => {
			hide();
			rows.splice(rows.indexOf(row), 1);
			line.remove();
			status.hidden = true;
			add.hidden = false;
			(rows.at(-1)?.name || add).focus();
		}, 'neutral');
		remove.setAttribute('aria-label', '移除此请求头');
		const line = div('pc-forward-header', field('名称', name),
			div('pc-field', E('span', {}, '值'), div('pc-forward-value', value, eye)), remove);
		const row = { name, value, hide };
		rows.push(row);
		headers.append(line);
		add.hidden = rows.length >= 16;
		if (focus) name.focus();
	}
	for (const line of (f.Headers || '').split(/\r?\n/)) {
		const colon = line.indexOf(':');
		if (colon > 0) makeRow(line.slice(0, colon), line.slice(colon + 1).trim(), false);
	}
	const preview = E('pre', { hidden: true }), status = div('pc-note');
	status.hidden = true;
	const payload = div('pc-stack', field('正文格式', format), field('请求体', body));
	const variables = div('pc-flex pc-forward-vars', ...[
		['from', '主叫'], ['to', '被叫'], ['number', '号码'], ['extension', '分机'],
		['direction', '方向'], ['target', '路由目标'], ['time', '通知时间'], ['started', '开始时间'],
		['elapsed', '距开始秒数'], ['duration', '通话秒数'], ['result', '呼叫结果'], ['id', '通话 ID'], ['event', '事件'], ['device', '设备'],
	].map(([key, name]) => button(`${name} {${key}}`, () => {
		const editor = method.value === 'GET' ? url : body;
		editor.focus();
		editor.setRangeText(`{${key}}`, editor.selectionStart, editor.selectionEnd, 'end');
		preview.hidden = status.hidden = true;
	}, 'neutral')));
	const previewButton = button('预览请求体', async () => {
		preview.textContent = (await api('previewCallNotify', draft())).body || '无请求体';
		preview.hidden = false;
	}, 'neutral');
	function draft() {
		const seconds = (el, max, label, min = 1) => {
			const n = Number(el.value);
			if (el.value === '' || !Number.isInteger(n) || n < min || n > max) throw Error(`${label}须为 ${min} 至 ${max} 秒`);
			return n;
		};
		const entries = [];
		for (const {name, value} of rows) {
			const k = name.value.trim(), v = value.value.trim();
			if (!k && !v) continue;
			if (!k || !v) throw Error('请填写请求头的名称和值');
			entries.push(`${k}: ${v}`);
		}
		const Directions = directions.selected(), Events = events.selected();
		if (!Directions.length || !Events.length) throw Error('请至少选择一个呼叫方向和一个通知时机');
		return { CallNotify: { Enabled: enabled.checked, Directions, Events, Once: repeat.value === 'once',
			Delay: timing.hidden ? f.Delay || 0 : seconds(delay, 120, '首次延迟', 0),
			Interval: timing.hidden || intervalField.hidden ? f.Interval || 10 : seconds(interval, 120, '重复间隔'),
			Timeout: seconds(timeout, 30, '请求超时'), URL: url.value.trim(), Method: method.value, Format: format.value,
			Body: body.value, Headers: entries.join('\n'), Expect: expect.value.trim() } };
	}
	const sync = () => {
		timing.hidden = !events.selected().includes('ringing');
		intervalField.hidden = repeat.value === 'once';
		previewButton.hidden = payload.hidden = method.value === 'GET';
		preview.hidden = status.hidden = true;
	};
	format.onchange = () => {
		if (!body.value || body.value === x.defaultBody) body.value = format.value === 'application/json' ? x.defaultBody : '';
	};
	directions.node.onchange = events.node.onchange = repeat.onchange = method.onchange = sync;
	sync();
	const hideSecrets = () => { urlEye.hide(); rows.forEach(row => row.hide()); };
	root.replaceChildren(div('pc-forward', card('呼叫通知', div('pc-stack', toggle,
		directions.node, events.node, timing,
		E('strong', { class: 'pc-forward-section' }, 'Webhook'),
		div('pc-field', E('span', {}, 'Webhook 地址'), div('pc-forward-value', url, urlEye.eye)),
		div('pc-form', field('请求方法', method), field('请求超时（秒）', timeout), field('成功响应条件', expect)), payload, variables,
		div('pc-stack pc-forward-section', E('strong', {}, '附加请求头'), headers, flex(add)),
		flex(button('保存设置', async () => { await api('saveCallNotify', draft()); hideSecrets(); notice('呼叫通知已保存'); }),
			previewButton,
			button('测试发送', async () => {
				status.hidden = true;
				const r = await api('testCallNotify', draft());
				status.textContent = r.result;
				status.className = 'pc-note ' + (r.success ? 'pc-good' : 'pc-error');
				status.hidden = false;
			}, 'neutral')), preview, status))));
	root.addEventListener('input', event => {
		event.stopPropagation();
		preview.hidden = status.hidden = true;
	});
	return hideSecrets;
}

function sipPage(root, d) {
	const s = d.config,
		users = listOf(s.Users),
		rules = listOf(s.Rules),
		[enabled, toggle] = check(s.Enabled, '启用 SIP 服务');
	const gateway = select([]),
		family = select([]),
		familyField = field('地址类型', family),
		source = input(s.Trusted, '默认仅限本接口网段'),
		endpoint = div('pc-endpoint'),
		serverState = div('pc-kpis'),
		warning = div('pc-note'),
		outPolicy = select(
			[
				['off', '禁止全部外呼'],
				['all', '允许全部号码'],
				['allow', '仅允许白名单'],
				['deny', '拦截黑名单'],
			],
			s.Policy || (s.Allow ? 'allow' : 'off'),
		),
		allow = E('textarea', { rows: 4, placeholder: '例如 10086 或 138*' }),
		deny = E('textarea', { rows: 4, placeholder: '例如 400* 或 95000' }),
		allowField = field('外呼白名单', allow),
		denyField = field('外呼黑名单', deny),
		listHint = note('每行一个号码，也可用空格分隔。138* 匹配所有以 138 开头的号码。'),
		dialFrom = select([]),
		dialNumber = input('', '输入电话号码或分机号', 'tel'),
		dialOut = div('pc-note'),
		historyBox = div(''),
		historyWarning = div('pc-note pc-error'),
		historyPosition = small('');
	allow.value = s.Allow || '';
	deny.value = s.Deny || '';
	let lastHistory = '', historyPage = 0, historyRevision = 0, historyChanging = false;
	let historySecrets = [];
	const changeHistory = async (page, clear = false) => {
		if (historyChanging) return;
		if (clear && !confirm('清空全部通话记录？此操作无法撤销。')) return;
		historyChanging = true;
		historyRevision++;
		try {
			if (clear) await api('clearCalls', { Confirm: 'clear' });
			updateState(await api('sip', { Index: page }));
		} finally {
			historyChanging = false;
		}
	};
	const historyPrev = button('上一页', () => changeHistory(historyPage - 1), 'neutral'),
		historyNext = button('下一页', () => changeHistory(historyPage + 1), 'neutral'),
		historyClear = button('清空记录', () => changeHistory(0, true), 'remove'),
		historyNav = flex(historyPrev, historyPosition, historyNext);
	const hideHistory = () => historySecrets.forEach((secret) => secret.hide());
	window.addEventListener('pagehide', hideHistory);
	document.addEventListener('visibilitychange', () => { if (document.hidden) hideHistory(); });
	let selected = s.Gateway || '';
	const method = select(
		[
			['all', '呼叫所有已注册分机'],
			['one', '只呼叫指定分机'],
			['rules', '按号码规则分配'],
			['off', '不转接来电'],
		],
		s.Route || 'all',
	);
	const target = select([]),
		dialTimeout = input(s.DialTimeout || 45, '5 至 90 秒', 'number'),
		timeout = input(s.Timeout || 38, '5 至 90 秒', 'number'),
		reject = select(
			[
				['single', '仅停止该分机振铃'],
				['end', '挂断蜂窝来电并停止全部振铃'],
			],
			s.Reject || 'single',
		);
	const userBox = div(''),
		ruleBox = div(''),
		testNumber = input('', '输入模拟来电号码', 'tel'),
		testOut = div('pc-note');
	let dirty = false;
	window.addEventListener('beforeunload', (e) => {
		if (dirty && root.isConnected) {
			e.preventDefault();
			e.returnValue = '';
		}
	});
	function choices() {
		return users.map((x) => [
			x.ID,
			(x.Name ? x.Name + ' · ' : '') + (x.ID || '未填写号码') + (x.Enabled ? '' : '（已停用）'),
		]);
	}
	function optionList(el, options, value) {
		el.replaceChildren(...options.map(([v, n]) => E('option', { value: v }, txt(n))));
		if (value != null && options.some((x) => x[0] === value)) el.value = value;
	}
	function updateEndpoints() {
		const eps = listOf(d.endpoints),
			names = [...new Set(eps.map((e) => e.Network))];
		const name = gateway.value || selected.split(':')[0] || names[0];
		if (name && !names.includes(name)) names.unshift(name);
		optionList(
			gateway,
			names.map((n) => [n, eps.some((e) => e.Network === n) ? n : n + '（未连接）']),
			name,
		);
		refreshFamily(false);
	}
	function refreshFamily(changed) {
		const eps = listOf(d.endpoints).filter((e) => e.Network === gateway.value);
		if (changed || !selected) selected = eps[0]?.Key || '';
		const values = eps.map((e) => [e.Key, e.IP.includes(':') ? 'IPv6' : 'IPv4']);
		if (selected && !eps.some((e) => e.Key === selected))
			values.push([selected, (selected.endsWith(':6') ? 'IPv6' : 'IPv4') + '（暂无地址）']);
		optionList(family, values, selected);
		familyField.hidden = values.length < 2;
		address();
	}
	function address() {
		const ep = listOf(d.endpoints).find((e) => e.Key === selected);
		const value = ep ? (ep.IP.includes(':') ? '[' + ep.IP + ']' : ep.IP) + ':5062' : '';
		endpoint.replaceChildren(
			small('SIP 注册地址 · UDP'),
			E('strong', {}, txt(value || '当前接口暂无可用地址')),
		);
		if (value)
			endpoint.append(
				button(
					'复制地址',
					async () => {
						await navigator.clipboard.writeText(value);
						notice('地址已复制');
					},
					'neutral',
				),
			);
		source.placeholder = ep?.Subnet || '请填写来源网段';
		warning.textContent = ep
			? '默认允许 ' + ep.Subnet + ' 内的设备注册。'
			: '请在「网络 → 接口」检查此接口。';
	}
	function drawUsers() {
		userBox.replaceChildren();
		if (!users.length) userBox.append(note('暂无分机账号。'));
		users.forEach((x, i) => {
			const number = input(x.ID, '例如 1001'),
				name = input(x.Name, '例如 客厅手机'),
				password = input(x.Password, x.saved ? '已保存，留空保留' : '至少 10 个字符', 'password'),
				[on, onLabel] = check(x.Enabled, '启用'),
				[out, outLabel] = check(x.Outbound, '允许蜂窝外呼');
			number.inputMode = 'numeric';
			number.oninput = () => {
				x.ID = number.value.trim();
				refreshTargets();
			};
			name.oninput = () => {
				x.Name = name.value.trim();
				refreshTargets();
			};
			password.oninput = () => (x.Password = password.value);
			on.onchange = () => {
				x.Enabled = on.checked;
				refreshTargets();
			};
			out.onchange = () => (x.Outbound = out.checked);
			const state = tag('', false);
			x.badge = state;
			const remove = button(
				'移除',
				() => {
					if (x.saved && !confirm('保存后此分机将无法再次注册，确定移除？')) return;
					users.splice(i, 1);
					dirty = true;
					drawUsers();
					refreshTargets();
				},
				'remove',
			);
			userBox.append(
				div(
					'pc-item',
					div('pc-flex pc-between', flex(state, onLabel, outLabel), remove),
					div('pc-form', field('分机号', number), field('名称', name), field('注册密码', password)),
					flex(
						button(
							'生成密码',
							() => {
								password.value = Array.from(crypto.getRandomValues(new Uint8Array(12)), (v) =>
									v.toString(16).padStart(2, '0'),
								).join('');
								x.Password = password.value;
								password.type = 'text';
								dirty = true;
							},
							'neutral',
						),
						button(
							'显示 / 隐藏',
							() => (password.type = password.type === 'password' ? 'text' : 'password'),
							'neutral',
						),
					),
				),
			);
		});
		updateState(d);
	}
	function drawRules() {
		ruleBox.replaceChildren();
		rules.forEach((r, i) => {
			const number = input(r.Pattern, '号码、前缀* 或 *'),
				to = select([]);
			number.oninput = () => (r.Pattern = number.value.trim());
			optionList(to, [['all', '全部分机'], ['off', '不转接'], ...choices()], r.Target);
			if (!Array.from(to.options).some((o) => o.value === r.Target)) {
				to.add(new Option('目标已移除，请重选', r.Target));
				to.value = r.Target;
			}
			to.onchange = () => (r.Target = to.value);
			const move = (n) => {
				if (i + n < 0 || i + n >= rules.length) return;
				rules.splice(i, 1);
				rules.splice(i + n, 0, r);
				dirty = true;
				drawRules();
			};
			const up = button('上移', () => move(-1), 'neutral'),
				down = button('下移', () => move(1), 'neutral');
			up.disabled = !i;
			down.disabled = i === rules.length - 1;
			ruleBox.append(
				div(
					'pc-item',
					div('pc-form', field('规则 ' + (i + 1) + ' · 来电号码', number), field('呼叫目标', to)),
					flex(
						up,
						down,
						button(
							'移除',
							() => {
								rules.splice(i, 1);
								dirty = true;
								drawRules();
							},
							'remove',
						),
					),
				),
			);
		});
	}
	function refreshTargets() {
		const ids = choices(),
			current = target.value || s.Target;
		if (current && !ids.some(([id]) => id === current)) ids.unshift([current, '目标已移除，请重选']);
		optionList(target, ids, current);
		optionList(dialFrom, choices(), dialFrom.value);
		dialOut.textContent = '';
		drawRules();
		testOut.textContent = '';
	}
	function draft() {
		return {
			Enabled: enabled.checked,
			Mode: 'local',
			Gateway: selected,
			Trusted: source.value.trim(),
			Policy: outPolicy.value,
			Allow: allow.value.trim(),
			Deny: deny.value.trim(),
			Route: method.value,
			Target: target.value,
			Reject: reject.value,
			Timeout: Number(timeout.value),
			DialTimeout: Number(dialTimeout.value),
			Users: users.map(({ ID, Name, Password, Enabled, Outbound }) => ({
				ID,
				Name,
				Password,
				Enabled,
				Outbound,
			})),
			Rules: rules,
		};
	}
	function updateState(x) {
		d = x;
		const online = x.online || {};
		const records = listOf(x.history),
			pages = x.historyPages || 1,
			key = JSON.stringify(records);
		historyPage = x.historyPage || 0;
		historyWarning.textContent = x.historyWarning || '';
		historyWarning.hidden = !x.historyWarning;
		historyClear.hidden = !records.length && !x.historyWarning;
		historyNav.hidden = pages < 2;
		historyPrev.hidden = historyPage === 0;
		historyNext.hidden = historyPage + 1 >= pages;
		historyPosition.textContent = `${historyPage + 1} / ${pages}`;
		if (lastHistory !== key) {
			lastHistory = key;
			hideHistory();
			historySecrets = [];
			historyBox.replaceChildren(
				...records.map((c) => {
					const duration = Math.floor(c.Seconds / 60) + ' 分 ' + (c.Seconds % 60) + ' 秒';
					const incoming = c.Direction === '来电';
					const secret = c.Number && privateValue(incoming ? '来电号码' : '被叫号码', 'phone', c.Number);
					if (secret) historySecrets.push(secret);
					const number = secret ? secret.node : E('span', {}, txt('未知号码'));
					const extension = E('span', {}, txt(c.Extension || '未分配'));
					const arrow = E('span', { 'aria-hidden': 'true' }, txt('→'));
					return div(
						'pc-item',
						div(
							'pc-flex pc-between',
							flex(
								tag(c.Direction, c.Result === '已接通'),
								E('strong', { class: 'pc-call-route' }, incoming
									? [number, arrow, extension]
									: [extension, arrow, number]),
							),
							small(new Date(c.Time * 1000).toLocaleString('zh-CN')),
						),
						flex(small(c.Result), small(duration), ...(c.Media ? [small(c.Media)] : [])),
					);
				}),
			);
			if (!records.length) historyBox.append(note('暂无通话记录'));
		}
		serverState.replaceChildren(
			kpi('SIP 服务', x.registration, 'UDP · 5062', x.registration === '监听中'),
			kpi(
				'在线分机',
				Object.keys(online).length + ' / ' + listOf(x.config.Users).filter((u) => u.Enabled).length,
				'已注册 / 已启用',
			),
			kpi('蜂窝线路', x.line, '单线通话', !x.busy),
			kpi('语音通道', x.profile ? '已就绪' : '未就绪', '蜂窝通话', x.profile),
		);
		users.forEach((x) => {
			if (x.badge) {
				const addr = x.Enabled && online[x.ID];
				x.badge.textContent = addr ? '在线 · ' + addr : x.Enabled ? '未注册' : '已停用';
				x.badge.classList.toggle('pc-on', !!addr);
			}
		});
	}
	users.forEach((x) => (x.saved = true));
	drawUsers();
	refreshTargets();
	updateEndpoints();
	const rulePanel = div(
		'',
		note('从上到下，首条命中即生效。可用完整号码、138* 这样的前缀，或末行 * 兜底。未命中时不转接。'),
		ruleBox,
		button(
			'添加规则',
			() => {
				rules.push({ Pattern: '', Target: 'all' });
				dirty = true;
				drawRules();
			},
			'neutral',
		),
	);
	const one = field('指定分机', target),
		policy = div(
			'',
			field('来电分配', method),
			one,
			rulePanel,
			div('pc-form', field('最长振铃（秒）', timeout), field('分机拒接时', reject)),
			note('第一个接听的分机接通后，其他分机停止振铃。振铃期间重新注册会补呼。'),
		);
	const test = card(
		'来电预览',
		field('模拟主叫', testNumber),
		flex(
			button(
				'预览去向',
				async () => {
					const x = await api('previewRoute', {
						SIP: {
							Route: method.value,
							Target: target.value,
							Rules: rules,
							Users: users.map(({ ID }) => ({ ID })),
						},
						Number: testNumber.value.trim(),
					});
					const u = users.find((v) => v.ID === x.target);
					testOut.textContent =
						x.target === 'all'
							? '呼叫全部已注册分机'
							: x.target === 'off'
								? '不转接'
								: `分机 ${x.target} · ${!u?.Enabled ? '已停用' : d.online?.[x.target] ? '在线' : '未注册'}`;
				},
				'neutral',
			),
			small('按当前编辑内容预览，不发起通话'),
		),
		testOut,
	);
	const accounts = card(
		'分机账号',
		note('分机之间直接拨分机号。拨打外线需开启该分机的蜂窝外呼权限，并在「呼叫规则」中设置外呼策略。'),
		userBox,
		button(
			'添加分机',
			() => {
				if (users.length >= 16) throw Error('最多 16 个分机');
				let id = 1001;
				while (users.some((x) => x.ID === String(id))) id++;
				users.push({ ID: String(id), Name: '', Password: '', Enabled: true, Outbound: false });
				dirty = true;
				drawUsers();
				refreshTargets();
			},
			'neutral',
		),
	);
	const basics = div(
		'pc-grid',
		card(
			'SIP 服务',
			toggle,
			field('监听接口', gateway),
			familyField,
			endpoint,
			warning,
			E('details', {}, [
				E('summary', {}, '限制注册来源'),
				field('允许注册的来源网段', source),
				note('留空使用接口网段。指定单台设备时，IPv4 使用 /32，IPv6 使用 /128。'),
			]),
		),
		accounts,
	);
	const dialTest = card(
		'拨号预览',
		div('pc-form', field('主叫分机', dialFrom), field('被叫号码', dialNumber)),
		flex(
			button(
				'检查拨号',
				async () => {
					dialOut.textContent = '';
					const x = await api('previewDial', {
						Value: dialFrom.value,
						Number: dialNumber.value.trim(),
						SIP: {
							Policy: outPolicy.value,
							Allow: allow.value.trim(),
							Deny: deny.value.trim(),
							Users: users.map(({ ID, Enabled, Outbound }) => ({ ID, Enabled, Outbound })),
						},
					});
					dialOut.className = 'pc-note ' + (x.kind === 'block' ? 'pc-error' : 'pc-good');
					dialOut.textContent =
						{ block: '拦截', internal: '内线', mobile: '允许蜂窝外呼' }[x.kind] + ' · ' + x.reason;
				},
				'neutral',
			),
			small('按当前编辑内容判断，不会拨号'),
		),
		dialOut,
	);
	const outbound = card(
		'蜂窝外呼',
		div('pc-form', field('外呼策略', outPolicy), field('等待接听（秒）', dialTimeout)),
		allowField,
		denyField,
		listHint,
		note('仅对有外呼权限的分机生效。已配置的分机号优先走内线，离线或停用时不会转拨外线。'),
	);
	const routes = div(
		'pc-grid',
		div('pc-stack', card('蜂窝来电', policy), test),
		div('pc-stack', outbound, dialTest),
	);
	function sync() {
		dialTimeout.parentElement.hidden = outPolicy.value === 'off';
		allowField.hidden = outPolicy.value !== 'allow';
		denyField.hidden = outPolicy.value !== 'deny';
		listHint.hidden = allowField.hidden && denyField.hidden;
		dialOut.textContent = '';
		rulePanel.hidden = method.value !== 'rules';
		one.hidden = method.value !== 'one';
		testOut.textContent = '';
	}
	method.onchange = sync;
	outPolicy.onchange = sync;
	gateway.onchange = () => {
		source.value = '';
		refreshFamily(true);
	};
	family.onchange = () => {
		selected = family.value;
		source.value = '';
		address();
	};
	sync();
	const save = button('保存并应用', async () => {
		if (enabled.checked && !listOf(d.endpoints).some((e) => e.Key === selected))
			throw Error('请选择已连接的监听接口');
		if (enabled.checked && d.config.Enabled && !confirm('应用设置后，分机需要重新注册。继续？')) return;
		if (
			!Number.isInteger(Number(dialTimeout.value)) ||
			Number(dialTimeout.value) < 5 ||
			Number(dialTimeout.value) > 90
		)
			throw Error('外呼等待时间为 5 至 90 秒');
		await api('saveSip', { SIP: draft() });
		const next = await api('sip', { Index: historyPage });
		dirty = false;
		users.forEach((x) => {
			x.Password = '';
			x.saved = true;
		});

		drawUsers();
		updateState(next);
		notice('SIP 设置已保存');
	});
	const footer = div('pc-footer', save);
	const notifyPanel = div('');
	let notifyLoading = false, hideNotifySecrets;
	async function showNotify() {
		if (hideNotifySecrets || notifyLoading) return;
		notifyLoading = true;
		notifyPanel.replaceChildren(note('正在读取设置…'));
		try { hideNotifySecrets = callNotifyPanel(notifyPanel, await api('callNotify')); }
		catch (e) { notifyPanel.replaceChildren(note(e.message), button('重试', showNotify, 'neutral')); }
		finally { notifyLoading = false; }
	}
	const sections = tabs([
		['服务与分机', basics],
		['呼叫规则', routes],
		['呼叫通知', notifyPanel],
		['通话记录', card('最近通话', historyWarning, historyBox, div('pc-flex pc-between', historyNav, historyClear))],
	], index => {
		footer.hidden = index >= 2;
		if (index !== 3) hideHistory();
		if (index === 2) showNotify();
		else hideNotifySecrets?.();
	});
	root.append(serverState, sections, footer);
	root.addEventListener('input', (event) => {
		if (![testNumber, dialFrom, dialNumber].includes(event.target)) dirty = true;
		if (event.target !== testNumber) dialOut.textContent = '';
		if ([dialFrom, dialNumber].includes(event.target)) return;
		testOut.textContent = '';
	});
	poll.add(async () => {
		if (!root.isConnected || historyChanging) return;
		try {
			const revision = historyRevision;
			const next = await api('sip', { Index: historyPage });
			if (revision !== historyRevision) return;
			const changed = JSON.stringify(next.endpoints) !== JSON.stringify(d.endpoints);
			updateState(next);
			if (changed) updateEndpoints();
		} catch (e) {
			notice('暂时无法获取网关状态', true);
		}
	}, 5);
}
function bytes(n) {
	let i = 0;
	while (n >= 1000 && i < 4) {
		n /= 1000;
		i++;
	}
	return n.toFixed(i ? 2 : 0) + ' ' + ['B', 'KB', 'MB', 'GB', 'TB'][i];
}
function traffic(root, d) {
	const chooser = select(
			simChoices,
			d.slot,
		),
		box = div(''),
		stats = div('pc-kpis'),
		progress = div(''),
		days = div(''),
		months = div(''),
		live = tag('', false);
	const name = input('', '例如 主卡流量套餐'),
		quota = input(0, '0 表示不限量', 'number'),
		daily = input(0, '0 表示不限量', 'number'),
		day = select(Array.from({ length: 31 }, (_, i) => [i + 1, '每月 ' + (i + 1) + ' 日'])),
		mode = select([
			['both', '上下行合计'],
			['rx', '仅下行'],
			['tx', '仅上行'],
		]),
		cal = input('', '留空保持不变', 'number');
	for (const el of [quota, daily, cal]) {
		el.min = 0;
		el.max = 1000000;
		el.step = 'any';
	}
	function table(el, rows) {
		const entries = Object.entries(rows || {}).sort(([a], [b]) => b.localeCompare(a));
		el.replaceChildren();
		if (!entries.length) {
			el.append(note('暂无用量记录'));
			return;
		}
		el.append(
			E('table', { class: 'pc-usage' }, [
				E('thead', {}, [
					E(
						'tr',
						{},
						['日期', '下行', '上行', '合计'].map((n) => E('th', {}, txt(n))),
					),
				]),
				E(
					'tbody',
					{},
					entries.map(([date, r]) =>
						E(
							'tr',
							{},
							[date, bytes(r.RX), bytes(r.TX), bytes(r.RX + r.TX)].map((n) => E('td', {}, txt(n))),
						),
					),
				),
			]),
		);
	}
	function update(x, fill = false) {
		if (String(x.slot) !== chooser.value) return;
		d = x;
		const p = x.plan,
			u = x.usage,
			cap = p.Quota * 1e9,
			r = x.days?.[x.today] || { RX: 0, TX: 0 },
			m = x.months?.[x.today.slice(0, 7)] || { RX: 0, TX: 0 };
		if (fill) {
			name.value = p.Name || '';
			quota.value = p.Quota;
			daily.value = p.Daily;
			day.value = p.Day;
			mode.value = p.Mode;
			cal.value = '';
		}
		live.textContent = x.online ? '当前在线 · ' + x.device : x.activeSlot === x.slot ? '等待联网' : '未选用';
		live.classList.toggle('pc-on', x.online);
		stats.replaceChildren(
			kpi('今日流量', bytes(r.RX + r.TX), '下行 ' + bytes(r.RX) + ' / 上行 ' + bytes(r.TX)),
			kpi('当月流量', bytes(m.RX + m.TX), '自然月统计'),
			kpi('套餐周期已用', bytes(x.total), u.Period),
			kpi(
				'套餐剩余',
				cap ? bytes(Math.max(0, cap - x.total)) : '不限量',
				p.Name || '未设置套餐名称',
				cap > x.total,
			),
		);
		progress.replaceChildren(
			div(
				'pc-flex pc-between',
				txt('每周期额度 · ' + (cap ? bytes(cap) : '不限量')),
				txt('下次重置 · ' + x.next),
			),
			E('progress', { max: cap || 1, value: cap ? Math.min(cap, x.total) : 0 }),
			div(
				'pc-flex pc-between',
				small('每日参考额度 · ' + (p.Daily ? bytes(p.Daily * 1e9) : '不限量')),
				small(x.updated ? '更新于 ' + new Date(x.updated * 1000).toLocaleString('zh-CN') : '尚未采样'),
			),
		);
		if (x.legacy) progress.append(note('旧版双卡合计 ' + bytes(x.legacy) + '，单独保留，未计入新套餐。'));
		table(days, x.days);
		table(months, x.months);
	}
	let generation = 0, changed = false;
	for (const el of [name,quota,daily,day,mode,cal]) el.addEventListener('input', () => { changed = true; });
	const refresh = async (fill = false) => {
		const version = ++generation, requested = +chooser.value;
		const data = await api('traffic', { Slot: requested });
		if (version !== generation || requested !== +chooser.value || data.slot !== requested) return;
		update(data, fill);
		if (fill) changed = false;
	};
	chooser.onchange = async () => {
		if (changed && !confirm('放弃当前 SIM 未保存的套餐修改？')) {chooser.value = String(d.slot);return;}
		chooser.disabled = true;
		try {
			await refresh(true);
		} catch (e) {
			chooser.value = String(d.slot);
			notice(e.message, true);
		} finally {chooser.disabled = false; syncSimLabel(chooser);}
	};
	const save = button('保存设置', async () => {
		if (d.slot !== +chooser.value) throw Error('请等待流量数据加载完成');
		const v = {
			Name: name.value.trim(),
			Quota: +quota.value,
			Daily: +daily.value,
			Day: +day.value,
			Mode: mode.value,
		};
		if (!quota.checkValidity() || !daily.checkValidity() || !cal.checkValidity())
			throw Error('请检查额度和校准值');
		update(
			await api('saveTraffic', { Slot: d.slot, Plan: v, Calibration: cal.value === '' ? null : +cal.value }),
			true,
		);
		changed = false;
		notice('套餐设置已保存');
	});
	const reset = button(
		'清空当前卡记录',
		async () => {
			if (d.slot === +chooser.value && confirm(`清空 ${slotLabel(d.slot)} 的全部流量记录？其他卡不受影响。`))
				update(await api('reset', { Slot: d.slot }), true);
		},
		'remove',
	);
	root.append(
		simControl(chooser),
		div(
			'pc-flex pc-between pc-banner',
			live,
			button('刷新状态', () => refresh(), 'neutral'),
		),
		stats,
		card('套餐用量', progress),
		div(
			'pc-grid',
			card(
				'套餐与流量池',
				field('套餐名称', name),
				div('pc-form', field('每周期额度（GB）', quota), field('每日参考额度（GB）', daily)),
				div('pc-form', field('每月重置日', day), field('套餐计量方式', mode)),
				note('1 GB = 1000 MB，0 表示不限量。短月份按当月最后一天结算。'),
				field('校准本周期已用（GB，可选）', cal),
				note('校准不改变每日和每月历史，下个周期自动恢复实际统计。网卡用量仅供参考，以运营商账单为准。'),
				flex(save, reset),
			),
			div('pc-stack', card('最近每日用量', days), card('每月用量历史', months)),
		),
	);
	update(d, true);
	poll.add(async () => {
		if (root.isConnected && !document.hidden && !chooser.disabled) await refresh();
	}, 10);
}
async function renderTool(root) {
	if (mode === 'sms') return messages(root);
	const renderers = { sip: sipPage, traffic, data: mobileData, forward: forwarding, radio, terminal };
	const d = await api(mode === 'terminal' ? 'queries' : mode, mode === 'forward' ? { IncludeHeaders: true } : {});
	if (mode === 'terminal' && !d.activeSlot) return terminal(root,d);
	if (mode === 'terminal') return activeOnly(root, d.activeSlot, el => terminal(el,d));
	renderers[mode](root, d);
}

return view.extend({
	render: function () {
		const body = div(''),
			root = E('div', { id: 'phx-cellular' }, [
				E('style', {}, txt(css + extra)),
				div('pc-flex pc-head', div('pc-title', txt(titles[mode])), small('PHX-R3588  /  FM650')),
				hint,
				body,
			]);
		notice('');
		if (mode === 'overview' || mode === 'sim') overview(body);
		else renderTool(body).catch((e) => notice(e.message, true));
		return root;
	},
	handleSaveApply: null,
	handleSave: null,
	handleReset: null,
});
