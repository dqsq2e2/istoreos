#!/bin/sh

[ -n "$INCLUDE_ONLY" ] || {
	. /lib/functions.sh
	. ../netifd-proto.sh
	init_proto "$@"
}

proto_ncm_init_config() {
	no_device=1
	available=1
	proto_config_add_string "device:device"
	proto_config_add_string ifname
	proto_config_add_string apn
	proto_config_add_string auth
	proto_config_add_string username
	proto_config_add_string password
	proto_config_add_string pincode
	proto_config_add_string delay
	proto_config_add_string mode
	proto_config_add_string pdptype
	proto_config_add_boolean sourcefilter
	proto_config_add_boolean delegate
	proto_config_add_int profile
	proto_config_add_int simslot
	proto_config_add_int mtu
	proto_config_add_defaults
}

ncm_get_manufacturer() {
	local device="$1"
	local path

	path="$(readlink -f "/sys/class/tty/${device##*/}/device")"
	if [ -n "$path" ]; then
		path="${path%/*}"
		path="${path%/*}"
		if [ "$(cat "$path/idVendor" 2>/dev/null)" = "2cb7" ] &&
			[ "$(cat "$path/idProduct" 2>/dev/null)" = "0a05" ]; then
			echo fibocom-fm650
			return
		fi
	fi

	gcom -d "$device" -s /etc/gcom/getcardinfo.gcom |
		awk -v RS='[\r\n]+' 'NF && $0 !~ /AT\+CGMI/ { sub(/\+CGMI: /,""); print tolower($1); exit; }'
}

fm650_select_sim() {
	local device="$1" slot="$2" pin="$3" selected
	case "$slot" in 1|2) ;; *) return 1 ;; esac

	selected=$(gcom -d "$device" -s /etc/gcom/phx-fm650-sim.gcom) || return 1
	[ "$selected" != "$slot" ] || return 0
	# A stored PIN may belong to the previously selected card.
	[ -z "$pin" ] || return 1
	echo "Selecting FM650 SIM $slot"
	COMMAND="AT+GTDUALSIM=$((slot - 1))" gcom -d "$device" -s /etc/gcom/runcommand.gcom || return 1
	sleep 2
	[ "$(gcom -d "$device" -s /etc/gcom/phx-fm650-sim.gcom)" = "$slot" ]
}

fm650_cpin_state() {
	local device="$1" out
	out=$(gcom -d "$device" -s /etc/gcom/phx-fm650-cpin.gcom 2>/dev/null | tr -d '\r' | tail -n 1)
	case "$out" in
		READY|PIN|PUK|BUSY|ABSENT) echo "$out" ;;
		*) echo "ABSENT" ;;
	esac
}

fm650_reprobe_sim() {
	local device="$1"
	# FM650 units with AT+MSMPD=0,0 do not detect hot-inserted SIMs on their own.
	# Cycling UICC power via AT+SFUN=3/2/4 re-initializes the selected card cleanly
	# without switching slots or leaving CFUN at 0.
	if command -v flock >/dev/null 2>&1; then
		(
			flock -w 5 9 || :
			COMMAND="AT+SFUN=3" gcom -d "$device" -s /etc/gcom/runcommand.gcom >/dev/null 2>&1 || :
			sleep 1
			COMMAND="AT+SFUN=2" gcom -d "$device" -s /etc/gcom/runcommand.gcom >/dev/null 2>&1 || :
			sleep 2
			COMMAND="AT+SFUN=4" gcom -d "$device" -s /etc/gcom/runcommand.gcom >/dev/null 2>&1 ||
				COMMAND="AT+CFUN=1" gcom -d "$device" -s /etc/gcom/runcommand.gcom >/dev/null 2>&1 || :
		) 9>/var/lock/qmodem-at-_dev_ttyUSB1.lock
	else
		COMMAND="AT+SFUN=3" gcom -d "$device" -s /etc/gcom/runcommand.gcom >/dev/null 2>&1 || :
		sleep 1
		COMMAND="AT+SFUN=2" gcom -d "$device" -s /etc/gcom/runcommand.gcom >/dev/null 2>&1 || :
		sleep 2
		COMMAND="AT+SFUN=4" gcom -d "$device" -s /etc/gcom/runcommand.gcom >/dev/null 2>&1 ||
			COMMAND="AT+CFUN=1" gcom -d "$device" -s /etc/gcom/runcommand.gcom >/dev/null 2>&1 || :
	fi
}

fm650_wait_sim() {
	local interface="$1" device="$2" pin="$3" state attempt

	for attempt in 1 2 3 4; do
		[ -c "$device" ] || return 1
		state=$(fm650_cpin_state "$device")
		case "$state" in
			READY)
				return 0
				;;
			PIN)
				[ -n "$pin" ] && return 0
				echo "FM650 SIM requires PIN"
				proto_notify_error "$interface" PIN_REQUIRED
				proto_block_restart "$interface"
				return 1
				;;
			PUK)
				echo "FM650 SIM requires PUK"
				proto_notify_error "$interface" PUK_REQUIRED
				proto_block_restart "$interface"
				return 1
				;;
			BUSY)
				sleep 2
				;;
			*)
				# Confirm once after 2s in case a SIM switch just completed.
				[ "$attempt" -lt 2 ] && sleep 2 || break
				;;
		esac
	done

	# One immediate UICC re-probe before declaring NO_SIM so a card inserted
	# while wwan was down or reloading is recognized right away.
	fm650_reprobe_sim "$device"
	sleep 1
	state=$(fm650_cpin_state "$device")
	if [ "$state" = "BUSY" ]; then
		sleep 2
		state=$(fm650_cpin_state "$device")
	fi
	case "$state" in
		READY)
			echo "FM650 SIM card detected"
			rm -f /tmp/phx-fm650-registration-reset
			sleep 3
			return 0
			;;
		PIN)
			echo "FM650 SIM card detected (PIN required)"
			[ -n "$pin" ] && return 0
			proto_notify_error "$interface" PIN_REQUIRED
			proto_block_restart "$interface"
			return 1
			;;
		PUK)
			proto_notify_error "$interface" PUK_REQUIRED
			proto_block_restart "$interface"
			return 1
			;;
	esac

	echo "No SIM card detected on FM650; waiting for SIM insertion"
	proto_notify_error "$interface" NO_SIM

	while [ -c "$device" ]; do
		sleep 10
		[ -c "$device" ] || return 1
		state=$(fm650_cpin_state "$device")
		if [ "$state" = "ABSENT" ]; then
			fm650_reprobe_sim "$device"
			sleep 1
			state=$(fm650_cpin_state "$device")
			if [ "$state" = "BUSY" ]; then
				sleep 2
				state=$(fm650_cpin_state "$device")
			fi
		fi
		case "$state" in
			READY)
				echo "FM650 SIM card detected"
				rm -f /tmp/phx-fm650-registration-reset
				sleep 3
				return 0
				;;
			PIN)
				echo "FM650 SIM card detected (PIN required)"
				[ -n "$pin" ] && return 0
				proto_notify_error "$interface" PIN_REQUIRED
				proto_block_restart "$interface"
				return 1
				;;
			PUK)
				proto_notify_error "$interface" PUK_REQUIRED
				proto_block_restart "$interface"
				return 1
				;;
		esac
	done
	return 1
}

proto_ncm_setup() {
	local interface="$1"

	local connect context_type devname devpath finalize ifpath initialize manufacturer setmode

	local delegate ip4table ip6table mtu sourcefilter $PROTO_DEFAULT_OPTIONS
	json_get_vars delegate ip4table ip6table mtu sourcefilter $PROTO_DEFAULT_OPTIONS

	local apn auth delay device ifname mode password pdptype pincode profile simslot username
	json_get_vars apn auth delay device ifname mode password pdptype pincode profile simslot username

	[ "$metric" = "" ] && metric="0"

	[ -n "$profile" ] || profile=1

	pdptype=$(echo "$pdptype" | awk '{print toupper($0)}')
	[ "$pdptype" = "IP" -o "$pdptype" = "IPV6" -o "$pdptype" = "IPV4V6" ] || pdptype="IP"

	[ "$pdptype" = "IPV4V6" ] && context_type=3
	[ -z "$context_type" -a "$pdptype" = "IPV6" ] && context_type=2
	[ -n "$context_type" ] || context_type=1

	[ -n "$ctl_device" ] && device=$ctl_device

	[ -n "$device" ] || {
		echo "No control device specified"
		proto_notify_error "$interface" NO_DEVICE
		proto_set_available "$interface" 0
		return 1
	}

	local hotplug_modem=0
	[ "$device" != /dev/phx-fm650-at ] || hotplug_modem=1
	if [ "$hotplug_modem" = 1 ]; then
		# USB may enumerate after netifd starts. Keep the interface
		# available so the tty hotplug can request another setup.
		local attempt=0
		while [ ! -c "$device" ] && [ "$attempt" -lt 25 ]; do
			sleep 1
			attempt=$((attempt + 1))
		done
		[ -c "$device" ] || {
			echo "Waiting for the PHX cellular modem"
			proto_notify_error "$interface" NO_DEVICE
			return 1
		}
	fi

	device="$(readlink -f "$device")"
	[ -e "$device" ] || {
		echo "Control device not valid"
		[ "$hotplug_modem" = 1 ] || proto_set_available "$interface" 0
		return 1
	}

	[ -z "$ifname" ] && {
		devname="$(basename "$device")"
		case "$devname" in
		'ttyACM'*)
			devpath="$(readlink -f /sys/class/tty/$devname/device)"
			ifpath="$devpath/../*/net"
			;;
		'tty'*)
			devpath="$(readlink -f /sys/class/tty/$devname/device)"
			ifpath="$devpath/../../*/net"
			;;
		*)
			devpath="$(readlink -f /sys/class/usbmisc/$devname/device/)"
			ifpath="$devpath/net"
			;;
		esac
		ifname="$(ls $(ls -1 -d $ifpath | head -n 1))"
	}

	[ -n "$ifname" ] || {
		echo "The interface could not be found."
		proto_notify_error "$interface" NO_IFACE
		[ "$hotplug_modem" = 1 ] || proto_set_available "$interface" 0
		return 1
	}

	start=$(date +%s)
	while true; do
		manufacturer=$(ncm_get_manufacturer "$device")
		[ "$manufacturer" = "error" ] && {
			manufacturer=""
		}
		[ -n "$manufacturer" ] && {
			break
		}
		[ -z "$delay" ] && {
			break
		}
		sleep 1
		elapsed=$(($(date +%s) - start))
		[ "$elapsed" -gt "$delay" ] && {
			break
		}
	done
	[ -z "$manufacturer" ] && {
		echo "Failed to get modem information"
		proto_notify_error "$interface" GETINFO_FAILED
		return 1
	}

	json_load "$(cat /etc/gcom/ncm.json)"
	json_select "$manufacturer"
	[ $? -ne 0 ] && {
		echo "Unsupported modem"
		proto_notify_error "$interface" UNSUPPORTED_MODEM
		proto_set_available "$interface" 0
		return 1
	}

	json_get_values initialize initialize
	for i in $initialize; do
		# A PDP mode change restarts netifd even when the radio is ready.
		# Preserve the radio state across this restart.
		if [ "$hotplug_modem" = 1 ] && [ "$manufacturer" = fibocom-fm650 ] &&
		   [ "$i" = "AT+CFUN=1" ] &&
		   gcom -d "$device" -s /etc/gcom/phx-fm650-ready.gcom >/dev/null 2>&1; then
			continue
		fi

		eval COMMAND="$i" gcom -d "$device" -s /etc/gcom/runcommand.gcom || {
			echo "Failed to initialize modem"
			proto_notify_error "$interface" INITIALIZE_FAILED
			return 1
		}
	done

	if [ "$manufacturer" = "fibocom-fm650" ]; then
		# The modem can start a PDP session on its own before netifd runs.
		# Closing an inactive session returns ERROR, which is safe here.
		COMMAND="AT+GTRNDIS=0,$profile" gcom -d "$device" -s /etc/gcom/runcommand.gcom >/dev/null 2>&1 || :
	fi

	if [ "$hotplug_modem" = 1 ] && [ "$manufacturer" = fibocom-fm650 ] && [ -n "$simslot" ]; then
		fm650_select_sim "$device" "$simslot" "$pincode" || {
			echo "Failed to select FM650 SIM $simslot"
			proto_notify_error "$interface" SIM_SWITCH_FAILED
			return 1
		}
	fi

	if [ "$hotplug_modem" = 1 ] && [ "$manufacturer" = fibocom-fm650 ]; then
		fm650_wait_sim "$interface" "$device" "$pincode" || return 1
	fi

	[ -n "$pincode" ] && {
		PINCODE="$pincode" gcom -d "$device" -s /etc/gcom/setpin.gcom || {
			echo "Unable to verify PIN"
			proto_notify_error "$interface" PIN_FAILED
			proto_block_restart "$interface"
			return 1
		}
	}

	if [ "$hotplug_modem" = 1 ] && [ "$manufacturer" = fibocom-fm650 ]; then
		fm650_restore_registration "$device" || return 1
	fi

	json_get_values configure configure
	echo "Configuring modem"
	for i in $configure; do
		eval COMMAND="$i" gcom -d "$device" -s /etc/gcom/runcommand.gcom || {
			echo "Failed to configure modem"
			proto_notify_error "$interface" CONFIGURE_FAILED
			return 1
		}
	done

	[ -n "$mode" ] && {
		json_select modes
		json_get_var setmode "$mode"
		[ -n "$setmode" ] && {
			echo "Setting mode"
			eval COMMAND="$setmode" gcom -d "$device" -s /etc/gcom/runcommand.gcom || {
				echo "Failed to set operating mode"
				proto_notify_error "$interface" SETMODE_FAILED
				return 1
			}
		}
		json_select ..
	}

	echo "Starting network $interface"
	json_get_vars connect
	[ -n "$connect" ] && {
		echo "Connecting modem"
		eval COMMAND="$connect" gcom -d "$device" -s /etc/gcom/runcommand.gcom || {
			echo "Failed to connect"
			proto_notify_error "$interface" CONNECT_FAILED
			return 1
		}
	}

	json_get_vars finalize

	echo "Setting up $ifname"
	proto_init_update "$ifname" 1
	proto_add_data
	json_add_string "manufacturer" "$manufacturer"
	proto_close_data
	proto_send_update "$interface"

	local zone="$(fw3 -q network "$interface" 2>/dev/null)"

	[ "$pdptype" = "IP" -o "$pdptype" = "IPV4V6" ] && {
		json_init
		json_add_string name "${interface}_4"
		json_add_string ifname "@$interface"
		json_add_string proto "dhcp"
		proto_add_dynamic_defaults
		[ -n "$zone" ] && json_add_string zone "$zone"
		[ -n "$ip4table" ] && json_add_string ip4table "$ip4table"

		json_close_object
		ubus call network add_dynamic "$(json_dump)"
	}

	[ "$pdptype" = "IPV6" -o "$pdptype" = "IPV4V6" ] && {
		json_init
		json_add_string name "${interface}_6"
		json_add_string ifname "@$interface"
		json_add_string proto "dhcpv6"
		json_add_string extendprefix 1
		[ "$delegate" = "0" ] && json_add_boolean delegate "0"
		[ "$sourcefilter" = "0" ] && json_add_boolean sourcefilter "0"
		proto_add_dynamic_defaults
		[ -n "$zone" ] && json_add_string zone "$zone"
		[ -n "$ip6table" ] && json_add_string ip6table "$ip6table"

		json_close_object
		ubus call network add_dynamic "$(json_dump)"
	}

	[ -n "$mtu" -a "$mtu" != 0 ] && {
		echo "Setting MTU of $ifname to $mtu"
		/sbin/ip link set dev $ifname mtu $mtu
	}

	[ -n "$finalize" ] && {
		eval COMMAND="$finalize" gcom -d "$device" -s /etc/gcom/runcommand.gcom || {
			echo "Failed to configure modem"
			proto_notify_error "$interface" FINALIZE_FAILED
			return 1
		}
	}
}

proto_ncm_teardown() {
	local interface="$1"

	local manufacturer disconnect

	local device profile
	json_get_vars device profile

	[ -n "$ctl_device" ] && device=$ctl_device

	[ -n "$device" ] || {
		echo "No control device specified"
		proto_notify_error "$interface" NO_DEVICE
		proto_set_available "$interface" 0
		return 1
	}

	local control_device="$device"
	device="$(readlink -f "$control_device")"
	[ -e "$device" ] || {
		# USB removal has already disconnected the on-board modem.
		[ "$control_device" != /dev/phx-fm650-at ] || return 0
		echo "Control device not valid"
		proto_set_available "$interface" 0
		return 1
	}

	[ -n "$profile" ] || profile=1

	echo "Stopping network $interface"

	json_load "$(ubus call network.interface.$interface status)"
	json_select data
	json_get_vars manufacturer
	[ $? -ne 0 -o -z "$manufacturer" ] && {
		# Fallback to direct detect, for proper handle device replug.
		manufacturer=$(ncm_get_manufacturer "$device")
		[ $? -ne 0 -o -z "$manufacturer" ] && {
			echo "Failed to get modem information"
			proto_notify_error "$interface" GETINFO_FAILED
			return 1
		}
		json_add_string "manufacturer" "$manufacturer"
	}

	json_load "$(cat /etc/gcom/ncm.json)"
	json_select "$manufacturer" || {
		echo "Unsupported modem"
		proto_notify_error "$interface" UNSUPPORTED_MODEM
		return 1
	}

	json_get_vars disconnect
	[ -n "$disconnect" ] && {
		eval COMMAND="$disconnect" gcom -d "$device" -s /etc/gcom/runcommand.gcom || {
			echo "Failed to disconnect"
			proto_notify_error "$interface" DISCONNECT_FAILED
			return 1
		}
	}

	proto_init_update "*" 0
	proto_send_update "$interface"
}
fm650_restore_registration() {
	local device="$1" restart=/tmp/phx-fm650-registration-reset attempt
	[ ! -e "$restart" ] || return 0

	# Only recover explicit deregistration. Leave an automatic search or
	# a registered radio alone, even when its PDP activation has failed.
	for attempt in 1 2 3; do
		gcom -d "$device" -s /etc/gcom/phx-fm650-deregistered.gcom >/dev/null 2>&1 || return 0
		[ "$attempt" = 3 ] || sleep 3
	done

	: > "$restart"
	echo "Restoring automatic operator selection on the FM650"
	COMMAND="AT+CFUN=0" gcom -d "$device" -s /etc/gcom/runcommand.gcom || return 1
	sleep 3
	COMMAND="AT+CFUN=1" gcom -d "$device" -s /etc/gcom/runcommand.gcom || return 1
	sleep 3
	COMMAND="AT+COPS=0" gcom -d "$device" -s /etc/gcom/runcommand.gcom
}

[ -n "$INCLUDE_ONLY" ] || {
	add_protocol ncm
}
