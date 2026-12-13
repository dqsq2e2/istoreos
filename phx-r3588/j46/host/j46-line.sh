#!/bin/sh
# RAM-only J46 audio profile. Call control and RTP stay with the stock modem.
set -eu
s=/tmp/phx-j46-bench
cd "$s"
export ALSA_CONFIG_PATH=$s/j46-alsa.conf
umask 077
adb() { HOME="$s" "$s/adb" -P 5038 "$@"; }
modem() {
    adb shell "( $1 ); printf '\nSTATUS=%d\n' \$?" | tr -d '\r' |
        awk '/^STATUS=/{ok=($0=="STATUS=0"); next} {print} END{exit !ok}'
}
at() {
    reply=$(flock /var/lock/qmodem-at-_dev_ttyUSB1.lock sms_tool -D -d /dev/phx-fm650-diag at "$1" | tr -d '\r')
    printf '%s\n' "$reply"
    printf '%s\n' "$reply" | grep -qx OK
}
ctrl() { modem "$s/pcm-hal-control $1"; sleep 2; }

idle() {
    at AT+CLCC | awk '/^\+CLCC:/{busy=1} /^OK$/{ok=1} END{exit busy||!ok}'
    at AT+CMODE? | grep -qx '+CMODE:0'
    at AT+DEBUGLOOP? | grep -qx '+LOOP:0'
    for f in /proc/asound/PCM/pcm0[pc]/sub0/status; do grep -qx closed "$f"; done
    modem 'set -e; for f in /proc/asound/card0/pcm*/sub0/status; do grep -qx closed "$f"; done'
}
ready() {
    grep -qx Y /sys/module/phx_pcm_bclk/parameters/agcp_voice
    grep -qx Y /sys/module/phx_pcm_bclk/parameters/invert_bclk
    grep -qx 64 /sys/module/phx_pcm_bclk/parameters/ratio
    grep -qx 1 /sys/module/phx_pcm_bclk/parameters/framing
    grep -qx 12288000 /sys/module/phx_pcm_bclk/parameters/mclk_hz
    modem 'set -e; cd /tmp/phx-j46-bench; test -f voice-period-bound; test -e /sys/bus/i2c/devices/3-001a/set_path; grep -qx Y /sys/module/fm650_adc_source/parameters/apply; grep -q fm650-voice-gain.so /proc/$(pidof audiohal)/maps; test "$(grep -c "SYS_IIS[01].*agcp_iis0" /etc/audio/config/audio_route.xml)" = 3; test "$(grep -c "modem_[du]l .*rate=\"16000\".*period_size=\"320\"" /etc/audio/config/audio_pcm.xml)" = 2'
    echo J46_PROFILE_READY
}
dt=/proc/device-tree/sound-modem
clock_source() {
    cmp -s "$dt/simple-audio-card,bitclock-master" "$dt/simple-audio-card,$1/phandle" &&
    cmp -s "$dt/simple-audio-card,frame-master" "$dt/simple-audio-card,$1/phandle"
}
stock_clock() {
    # The voice module restores the previous clock rate and DAI mode on unload.
    if [ -d /sys/module/phx_pcm_bclk ]; then rmmod phx_pcm_bclk; fi
}
case "${1:-}" in
    status) ready; exit;;
    run) shift; ready >&2; exec "$@";;
    enable|disable|check|preflight) ;;
    *) echo 'Usage: j46-line.sh enable|disable|status|check|preflight|run command...' >&2; exit 2;;
esac
exec 9>"$s/line.lock"
flock -n 9
idle
if [ "$1" = disable ]; then
    test -f line.enabled
    modem "set -e; cd $s; echo 0 >/sys/bus/i2c/devices/3-001a/set_path; sh pcm-voice-config.sh restore; sh j46-split.sh line restore"
    stock_clock
    rm -f line.enabled
    echo J46_PROFILE_OFF
    exit
fi
if [ "$1" = enable ]; then
    if [ -e line.enabled ]; then ready; exit; fi
    test ! -d /sys/module/phx_pcm_bclk
    if clock_source cpu; then
        from_codec=0
    elif clock_source codec; then
        from_codec=1
    else
        echo 'Unsupported I2S clock source' >&2
        exit 1
    fi
    modem "set -e; cd $s; test ! -e voice-period-bound; sh j46-codec-path.sh on; tinymix >line-before.mix"
    profile=0
    rollback() {
        if [ "$profile" = 1 ]; then modem "cd $s; echo 0 >/sys/bus/i2c/devices/3-001a/set_path; sh pcm-voice-config.sh restore" || true; fi
        stock_clock
    }
    trap rollback EXIT
    trap 'exit 1' INT TERM HUP
    insmod "$s/phx-agcp-clock.ko" from_codec="$from_codec" agcp_voice=1 mclk_hz=12288000 ratio=64 framing=1 invert_bclk=1
    modem "sh $s/pcm-voice-config.sh apply j46-i2s-agcp 1"
    profile=1
    ctrl audio_net=16
    ctrl audio_wb=1
    modem 'echo 1 >/sys/bus/i2c/devices/3-001a/set_path'
    ready
    : >line.enabled
    trap - EXIT INT TERM HUP
    exit
fi
# No media injection, stored audio, dial or answer.
ready
if [ "$1" = preflight ]; then
    at AT+CIREG? | grep -E '^\+CIREG: *[0-2],1(,|$)'
    modem 'test ! -d /sys/module/fm650_media_fifo'
else
    at AT+CIREG? | grep -qx '+CIREG:2,0'
fi
arecord -q -D j46 -r 16000 -c 1 -f S16_LE -t raw -d 8 /dev/null & rx=$!
tx=
voice=0
finish() {
    rc=$?; trap - EXIT INT TERM HUP
    if [ "$voice" = 1 ]; then at AT+CMODE=0 || rc=1; sleep 2; fi
    if [ -n "$tx" ]; then kill -INT "$tx" 2>/dev/null || true; wait "$tx" || true; fi
    if [ -n "$rx" ]; then kill -INT "$rx" 2>/dev/null || true; wait "$rx" || true; fi
    modem 'set -e; for f in /proc/asound/card0/pcm5[pc]/sub0/status; do grep -qx closed "$f"; done; tinymix SYS_IIS0 vbc_iis0; tinymix SYS_IIS1 vbc_iis0; tinymix 74 disable; tinymix 78 disable' || rc=1
    modem "sh $s/j46-split.sh line restore" || rc=1
    idle || rc=1
    exit "$rc"
}
trap finish EXIT
trap 'exit 1' INT TERM HUP
aplay -q -D j46 -c1 -r16000 -f S16_LE -d 8 -t raw /dev/zero & tx=$!
sleep 1
for f in /proc/asound/PCM/pcm0[pc]/sub0; do grep -xH 'state: RUNNING' "$f/status"; grep -xH 'rate: 16000 (16000/1)' "$f/hw_params"; done
at AT+CLCC | awk '/^\+CLCC:/{busy=1} /^OK$/{ok=1} END{exit busy||!ok}' 
grep -x '08: 040b3f3f' /sys/kernel/debug/regmap/fe490000.i2s/registers
voice=1
at AT+CMODE=2
sleep 2
ctrl voice_volume=4
modem 'set -e; for f in /proc/asound/card0/pcm5[pc]/sub0/status; do grep -xH "state: RUNNING" "$f"; done; tinymix SYS_IIS0 | grep ">agcp_iis0"; tinymix SYS_IIS1 | grep ">agcp_iis0"'
for f in /proc/asound/PCM/pcm0[pc]/sub0; do grep -xH 'state: RUNNING' "$f/status"; grep -H 'hw_ptr' "$f/status"; done
if [ "$1" = preflight ]; then at AT+CIREG? | grep -E '^\+CIREG: *[0-2],1(,|$)'; fi
echo J46_HAL_ROUTED
at AT+CMODE=0
voice=0
wait "$tx"; tx=
wait "$rx"; rx=
echo J46_DUPLEX_CLOSED
