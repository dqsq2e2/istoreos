#!/bin/sh
set -eu
target=/sys/devices/platform/soc/soc:ap-apb/24500000.i2c/i2c-3/3-001a
source=/sys/devices/i2c-6/6-001a
test -d /sys/module/fm650_nau8822_bus
test "$(readlink -f "$source/driver")" = /sys/bus/i2c/drivers/nau8822
helper=/tmp/phx-j46-bench/pcm-audio-mount
bound() { awk -v t="$target" '$5==t && $4=="/devices/i2c-6/6-001a" {ok=1} END{exit !ok}' /proc/self/mountinfo; }
case "$1" in
    on)
        if ! bound; then
            test "$(readlink -f "$source/of_node")" = "$(readlink -f "$target/of_node")"
            test ! -e "$target/driver"
            test ! -e "$target/set_path"
            "$helper" mount codec
            trap '"$helper" unmount codec' EXIT
            bound
            for control in set_path set_micgain set_outgain mute; do test -w "$target/$control"; done
            trap - EXIT
        fi
        echo CODEC_CONTROL_BOUND ;;
    off)
        bound
        "$helper" unmount codec
        test ! -e "$target/set_path"
        echo CODEC_CONTROL_UNBOUND ;;
    *) exit 2 ;;
esac
