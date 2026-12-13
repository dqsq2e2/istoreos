#!/bin/sh
set -eu
s=/tmp/phx-j46-bench
tag=$1
case "$tag" in ''|*[!a-zA-Z0-9-]*) exit 2;; esac
case "${2:-}:${3:-}" in host:observe|host:apdsp|host:port|host:speech|host:live|restore:|peer:|peer:live) ;; *) exit 2;; esac
if [ "$2" = restore ]; then
    tinymix > "$s/$tag-after.mix"
    awk '$2=="ENUM" && $4 ~ /^(VBC_IIS_|VBC_MUX_|ag_iis|SYS_IIS[01]$)/ && NF==5 {
        if (NR==FNR) val[$4]=$5; else if ($4 in val && val[$4]!=$5) print $4,val[$4]
    }' "$s/$tag-before.mix" "$s/$tag-after.mix" > "$s/$tag-restore.enum"
    while read -r name val; do tinymix "$name" "$val"; done < "$s/$tag-restore.enum"
    exit 0
fi
if [ "$2" = peer ]; then
    dma=/proc/asound/card0/sprd-dmaengine
    orig=$(awk '$1=="test_normal_cap_use_iram" {print $2}' "$dma")
    case "$orig" in 0x0|0x1) ;; *) exit 1;; esac
    trap 'echo "t_use_iram $((orig))" > "$dma"' EXIT
    echo 't_use_iram 0' > "$dma"
    tinymix 'S_NORMAL_AP01_P_CODEC SWITCH' 1
    tinymix 'S_NORMAL_AP01_C_CODEC SWITCH' 1
    tinymix ag_iis0_ext_sel enable
    tinymix ag_iis1_ext_sel enable
    tinymix SYS_IIS0 vbc_iis0
    tinymix SYS_IIS1 vbc_iis0
    tinymix VBC_IIS_MASTER_ENALBE disable
    tinymix VBC_IIS_MST_SEL_0_TYPE VBC_MASTER_EXTERNAL
    tinymix VBC_MUX_DAC0_IIS_PORT_SEL VBC_IIS_PORT_IIS0
    tinymix VBC_MUX_IIS0_PORT_DO_SEL IIS_DO_VAL_DAC0
    tinymix VBC_MUX_ADC0_IIS_PORT_SEL VBC_IIS_PORT_IIS0
    tinymix VBC_MUX_ADC0_SOURCE ADC_SOURCE_IIS
    tinymix VBC_MUX_ADC0 ADC_IN_IIS0_ADC
    for port in TX0 RX0; do
        tinymix VBC_IIS_${port}_WD_SEL WD_16BIT
        tinymix VBC_IIS_${port}_LRMOD_SEL RIGHT_HIGH
    done
    tinycap "$s/$tag-peer.wav" -D 0 -d 0 -r 48000 -c 2 -b 16 -p 640 -n 4 -T 20 &
    rx=$!
    if [ "${3:-}" = live ]; then
        (sleep 23; kill -INT "$rx" 2>/dev/null || true) &
        timer=$!
        wait "$rx"
        kill "$timer" 2>/dev/null || true
        exit 0
    fi
    tinyplay "$s/split-peer.wav" -D 0 -d 0 -p 960 -n 8 &
    tx=$!
    (sleep 23; kill -INT "$rx" "$tx" 2>/dev/null || true; sleep 1; kill -KILL "$rx" "$tx" 2>/dev/null || true) &
    timer=$!
    wait "$tx" || echo peer_playback_failed
    wait "$rx" || echo peer_capture_failed
    kill "$timer" 2>/dev/null || true
    exit 0
fi
adb() { HOME="$s" "$s/adb" -P 5038 "$@"; }
modem() {
    adb shell "( $1 ); printf '\nSTATUS=%d\n' \$?" | tr -d '\r' |
        awk '/^STATUS=/{ok=($0=="STATUS=0");next} {print} END{exit !ok}'
}
at() {
    reply=$(flock /var/lock/qmodem-at-_dev_ttyUSB1.lock sms_tool -D -d /dev/ttyUSB1 at "$1" | tr -d '\r')
    printf '%s\n' "$reply"
    printf '%s\n' "$reply" | grep -qx OK
}
at AT+CLCC | awk '/^\+CLCC:/{busy=1} /^OK$/{ok=1} END{exit busy||!ok}'
at AT+CMODE? | grep -qx '+CMODE:0'
at AT+DEBUGLOOP? | grep -qx '+LOOP:0'
test ! -e "$s/$tag-host.wav"
modem 'set -e; for f in /proc/asound/card0/pcm*/sub0/status; do grep -qx closed "$f"; done'
modem "tinymix > $s/$tag-before.mix"
voice=0
loop=0
peer=
mapped=0
tts=0
test_mode=$3
cleanup() {
    rc=$?
    trap - EXIT
    if [ "$tts" = 1 ]; then at AT+GTTS=0 || rc=1; fi
    if [ "$mapped" = 1 ]; then modem "$s/pcm-audio-mount unmount tts" || rc=1; fi
    if [ "$loop" = 1 ]; then at AT+DEBUGLOOP=0 || rc=1; sleep 2; fi
    if [ "$voice" = 1 ]; then at AT+CMODE=0 || rc=1; fi
    if [ -n "$peer" ]; then wait "$peer" || rc=1; fi
    modem 'for sw in S_VOICE_P_BT S_VOICE_C_BT S_NORMAL_AP01_P_CODEC S_NORMAL_AP01_C_CODEC; do tinymix "$sw SWITCH" 0; done' || rc=1
    if [ "$test_mode" != live ]; then modem "sh $s/pcm-voice-config.sh restore" || rc=1; fi
    modem "sh $s/j46-split.sh $tag restore" || rc=1
    modem 'pidof audiohal && grep -qx closed /proc/asound/card0/pcm5p/sub0/status && grep -qx closed /proc/asound/card0/pcm5c/sub0/status' || rc=1
    exit "$rc"
}
if [ "$3" != live ]; then modem "sh $s/pcm-voice-config.sh apply split"; fi
trap cleanup EXIT
trap 'exit 1' INT HUP TERM
snapshot() {
    cut -d' ' -f1 /proc/uptime
    modem 'p=/sys/module/fm650_iis_readback/parameters
        if [ -r "$p/iis" ] && grep -qx "state: RUNNING" /proc/asound/card0/pcm0c/sub0/status && (grep -qx "state: RUNNING" /proc/asound/card0/pcm0p/sub0/status || grep -qx "state: RUNNING" /proc/asound/card0/pcm5p/sub0/status); then
            cat "$p/clocks" "$p/iis" | grep -E "AGCP|FIFO|IIS_|DATAPATH|SRC_|MODULE_EN|PATH_CTRL|DMA_EN|DAT_FORMAT"
        fi'
    modem 'grep -HE "state:|closed|hw_ptr" /proc/asound/card0/pcm[05][pc]/sub0/status; tinymix | grep -E "S_VOICE_[PC]_(BT|CODEC)|MUX_IIS0_PORT_DO_SEL|MUX_ADC0_IIS_PORT_SEL"'
}
since=$(modem 'cut -d. -f1 /proc/uptime' | head -n 1)
arecord -q -D hw:CARD=PCM,DEV=0 -r 48000 -c 2 -f S16_LE -d 22 "$s/$tag-host.wav" &
rx=$!
sleep 1
extra=
if [ "$3" = live ]; then
    extra=live
    modem 'set -e; cd /tmp/phx-j46-bench; test ! -e synth48.wav; test "$(sha256sum /usr/bin/tinyplay | cut -d" " -f1)" = 25d02d72d0bfec8b1895637214d2a5a8e5f3fa5d19a8b025b85128420bc25661; cp /usr/bin/tinyplay tinyplay.stock; chmod 700 tinyplay.stock audio-tts; ./pcm-audio-mount mount tts'
    mapped=1
    modem 'grep -F " /usr/bin/tinyplay " /proc/self/mountinfo'
fi
modem "sh $s/j46-split.sh $tag peer $extra" &
peer=$!
aplay -q -D hw:CARD=PCM,DEV=0 "$s/split-tx.wav" &
tx=$!
sleep 5
snapshot
if [ "$3" = live ]; then
    tts=1
    at 'AT+GTTS=1,"9876543210123456789"'
    sleep 1
    snapshot
    sleep 7
    at AT+GTTS=0
    tts=0
    modem "mv $s/synth48.wav $s/$tag-ref.wav"
    adb pull "$s/$tag-ref.wav" "$s/$tag-ref.wav"
elif [ "$3" = speech ]; then
    sleep 6
elif [ "$3" = port ]; then
    modem 'set -e; tinymix ag_iis0_ext_sel enable; cat /sys/module/fm650_iis_readback/parameters/clocks'
    sleep 2
    snapshot
    sleep 3
    modem 'set -e; tinymix ag_iis0_ext_sel disable; cat /sys/module/fm650_iis_readback/parameters/clocks'
    sleep 1
    snapshot
else
voice=1
at AT+CMODE=2
if [ "${3:-}" = apdsp ]; then
    sleep 1
    modem 'set -e; for f in /proc/asound/card0/pcm5[pc]/sub0/status; do grep -qx "state: RUNNING" "$f"; done; tinymix VBC_MUX_IIS0_PORT_DO_SEL; tinymix VBC_MUX_ADC2_IIS_PORT_SEL'
    loop=1
    modem 'set -e; for ch in PLY RCD; do tinymix VBC_MUX_AP01_DSP_$ch | grep ">AP01_TO_DSP_ENABLE"; done'
    at AT+DEBUGLOOP=1
    sleep 2
    snapshot
    sleep 3
    modem 'dmesg | grep -Ei "mux_ap01_dsp|timeout and reset dsp" | tail -n 8'
    at AT+DEBUGLOOP=0
    loop=0
    sleep 2
else
    sleep 2
    snapshot
    sleep 4
    snapshot
fi
at AT+CMODE=0
voice=0
fi
sleep 2
snapshot
wait "$tx"
wait "$rx"
wait "$peer"
peer=
adb pull "$s/$tag-peer.wav" "$s/$tag-peer.wav"
modem 'dmesg | grep -E "scene_voice_startup|timeout and reset dsp|ASoC:.*failed" | tail -n 6'
modem 'dmesg' | awk -v since="$since" '/timeout and reset dsp/{sub(/^\[[[:space:]]*/, ""); if ($0+0>=since) exit 1}'
