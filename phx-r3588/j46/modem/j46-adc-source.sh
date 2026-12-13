#!/bin/sh
set -eu
cd /tmp/phx-j46-bench
case "$1" in on|off) ;; *) exit 2;; esac
for f in /proc/asound/card0/pcm*/sub0/status; do grep -qx closed "$f"; done
file=/sys/module/fm650_adc_source/parameters/apply
if [ "$1" = off ]; then
    if [ -e "$file" ]; then rmmod fm650_adc_source; fi
    test ! -e "$file"
    echo ADC_SOURCE_STOCK
    exit 0
fi
test "$(uname -r)" = 4.14.98
grep -qx sprdphonesc2730 /proc/asound/card0/id
echo '07cbd2b109656d6d113377b32f91592ce85c4651366bec51bf8369f00fc33a36  fm650_adc_source.ko' | sha256sum -c -
if [ ! -e "$file" ]; then
    insmod fm650_adc_source.ko apply=1
    trap 'rmmod fm650_adc_source' EXIT
fi
grep -qx Y "$file"
for n in 0 1 2 3; do
    name="VBC_MUX_ADC${n}_SOURCE"
    tinymix "$name" ADC_SOURCE_IIS
    tinymix "$name" | grep '>ADC_SOURCE_IIS'
    dmesg | grep vbc_mux_adc_source_put | tail -n 1 | grep -F "$name to ADC_SOURCE_IIS"
done
trap - EXIT
echo ADC_SOURCE_READY
