#!/bin/sh
set -eu

stage=/tmp/phx-j46-bench
config=/etc/audio/config
marker=$stage/voice-period-bound
mount_config=$stage/pcm-audio-mount
stock_pcm=5231b6222d0e3007336ff1b19ad89c0e59bd582bb479c76918c98211305a0445
stock_route=bc4f735e0255f727f08dc984f5eb9f9cb55e6a532dc4283dbe712e7e62a92a1f
gain_enabled=$stage/voice-gain-enabled

check_gain() {
    test -s "$stage/fm650-voice-gain.so" || return 1
    echo '05e08c68bbbb3b5d2ba5afc492b591fbaf0b283853b421ce3281aaab1db4bf60  /usr/bin/audiohal' | sha256sum -c - || return 1
    echo 'e53e5776f1c4f5c4792a059f278c31eeee27a706496115db3fb60ccc2a4273c0  /usr/lib/libtinyalsa.so' | sha256sum -c -
}

check_stock() {
    printf '%s  %s\n' "$stock_pcm" "$config/audio_pcm.xml" \
        "$stock_route" "$config/audio_route.xml" | sha256sum -c -
}

stop_hal() {
    start-stop-daemon -K -n audiohal -q || true
    for tick in 1 2 3 4 5; do
        if ! pidof audiohal >/dev/null; then return 0; fi
        sleep 0.2
    done
    return 1
}

start_hal() {
    if [ -e "$gain_enabled" ] || { [ -e "$marker" ] && [ "${fix_gain:-0}" = 1 ]; }; then
        check_gain || return 1
        start-stop-daemon -S -b -m -p "$stage/voice-period-hal.pid" -x /usr/bin/env -- LD_PRELOAD="$stage/fm650-voice-gain.so" /usr/bin/audiohal
    else
        start-stop-daemon -S -b -m -p "$stage/voice-period-hal.pid" -x /usr/bin/audiohal
    fi
    for tick in 1 2 3 4 5 6; do
        if pidof audiohal >/dev/null && [ -p /var/audio/mmi.audio.ctrl ]; then return 0; fi
        sleep 0.5
    done
    return 1
}

restore() {
    for target in runtime param; do
        if [ -e "$marker-$target" ]; then
            "$mount_config" unmount "$target" || return 1
            rm -f "$marker-$target"
        fi
    done
    if [ -f "$marker" ]; then
        "$mount_config" unmount config || return 1
        rm -f "$marker"
    fi
    check_stock && start_hal
}

case "$1" in
    gain-on|gain-off)
        test ! -e "$marker"
        check_stock
        for f in /proc/asound/card0/pcm*/sub0/status; do grep -qx closed "$f"; done
        if [ "$1" = gain-on ]; then check_gain; fi
        stop_hal
        trap 'rm -f "$gain_enabled"; stop_hal && start_hal' EXIT
        if [ "$1" = gain-on ]; then : >"$gain_enabled"; else rm -f "$gain_enabled"; fi
        start_hal
        sleep 1
        if [ "$1" = gain-on ]; then
            grep -q fm650-voice-gain.so /proc/$(pidof audiohal)/maps
            echo GAIN_ADAPTER_ACTIVE
        else
            if grep -q fm650-voice-gain.so /proc/$(pidof audiohal)/maps; then exit 1; fi
            echo STOCK_HAL_ACTIVE
        fi
        trap - EXIT
        ;;
    apply)
        test ! -e "$marker"
        test "$(readlink -f "$stage")" = /var/volatile/tmp/phx-j46-bench
        check_stock
        mkdir -p "$stage/audio-config"
        cp -a "$config/." "$stage/audio-config/"
        profile=${2:-j46}
        fix_gain=${3:-0}
        if [ "$fix_gain" = 1 ]; then check_gain; fi
        case "$profile" in j46-sync48-wire|j46-vbc-pad|j46-btsco-pad) echo 'Disabled: DSP timeout with this profile' >&2; exit 2;; esac
        case "$profile" in
            split)
                cp "$stage/split-route.xml" "$stage/audio-config/audio_route.xml"
                ;;
            j46-btsco)
                cp "$stage/voice-btsco-route.xml" "$stage/audio-config/audio_route.xml"
                ;;
            j46-btsco-start)
                cp "$stage/voice-btsco-start-route.xml" "$stage/audio-config/audio_route.xml"
                ;;
            j46-dsp-master|j46-i2s-master)
                cp "$stage/voice-i2s-route.xml" "$stage/audio-config/audio_route.xml"
                if [ "$profile" = j46-i2s-master ]; then
                    sed -i -E '/<modem_(dl|ul) / {s/rate="8000"/rate="16000"/;s/period_size="160"/period_size="320"/;}' "$stage/audio-config/audio_pcm.xml"
                fi
                sed -i -E '/<only_codec_p /,/<\/only_codec_p>/ {
                    /name="VBC_IIS_MASTER_ENALBE"/s/val="disable"/val="enable"/
                    /name="VBC_IIS_MST_SEL_0_TYPE"/s/VBC_MASTER_EXTERNAL/VBC_MASTER_INTERNAL/
                    /name="VBC_MUX_DAC1_IIS_PORT_SEL"/s/VBC_IIS_PORT_IIS0/VBC_IIS_PORT_MST_IIS0/
                    /name="VBC_MUX_IIS0_PORT_DO_SEL"/s/IIS0_PORT_DO_SEL/MST_IIS0_PORT_DO_SEL/
                }
                /<only_codec_c /,/<\/only_codec_c>/ {
                    /name="VBC_MUX_ADC2_IIS_PORT_SEL"/s/VBC_IIS_PORT_IIS0/VBC_IIS_PORT_MST_IIS0/
                }' "$stage/audio-config/audio_route.xml"
                grep -q 'name="VBC_MUX_MST_IIS0_PORT_DO_SEL" val="IIS_DO_VAL_DAC1"' "$stage/audio-config/audio_route.xml"
                ;;
            j46|j46-sync48|j46-sync48-dac0|j46-i2s-wb|j46-i2s-nb|j46-i2s-st|j46-i2s-tap|j46-i2s-tone|j46-i2s-usb|j46-i2s-digital|j46-i2s-agcp)
                if [ "$profile" = j46-i2s-digital ] || [ "$profile" = j46-i2s-agcp ]; then
                    grep -qx Y /sys/module/fm650_adc_source/parameters/apply
                    cp "$stage/j46-digital-route.xml" "$stage/audio-config/audio_route.xml"
                    if [ "$profile" = j46-i2s-agcp ]; then
                        sed -i -E '/<only_codec_[pc] /,/<\/only_codec_[pc]>/s/(name="SYS_IIS[01]" val=")vbc_iis0"/\1agcp_iis0"/' "$stage/audio-config/audio_route.xml"
                        test "$(grep -c 'name="SYS_IIS[01]" val="agcp_iis0"' "$stage/audio-config/audio_route.xml")" = 3
                    fi
                else
                    cp "$stage/voice-i2s-route.xml" "$stage/audio-config/audio_route.xml"
                fi
                if [ "$profile" = j46-i2s-usb ]; then
                    # Only change the FE5 backend. The physical transport remains J46.
                    sed -i -E '/<codec_[pc] /,/<\/codec_[pc]>/s/S_VOICE_([PC])_CODEC SWITCH/S_VOICE_\1_USB SWITCH/' "$stage/audio-config/audio_route.xml"
                    grep -q 'S_VOICE_C_USB SWITCH' "$stage/audio-config/audio_route.xml"
                fi
                if [ "$profile" = j46-i2s-tap ]; then
                    # The recorder owns AP01 until it closes after the call.
                    sed -i -E '/<codec_c /,/<\/codec_c>/ { /name="S_NORMAL_AP01_C_CODEC SWITCH"/d; }
                        /<only_codec_c /,/<\/only_codec_c>/ {
                            /name="VBC_MUX_ADC0_IIS_PORT_SEL"/s/VBC_IIS_PORT_IIS1/VBC_IIS_PORT_IIS0/
                            /name="VBC_IIS_RX0_WD_SEL"/s/WD_24BIT/WD_16BIT/
                        }' "$stage/audio-config/audio_route.xml"
                fi
                if [ "$profile" = j46-i2s-wb ] || [ "$profile" = j46-i2s-st ] || [ "$profile" = j46-i2s-tap ] || [ "$profile" = j46-i2s-tone ] || [ "$profile" = j46-i2s-usb ] || [ "$profile" = j46-i2s-digital ] || [ "$profile" = j46-i2s-agcp ]; then
                    sed -i -E '/<modem_(dl|ul) / {s/rate="8000"/rate="16000"/;s/period_size="160"/period_size="320"/;}' "$stage/audio-config/audio_pcm.xml"
                fi
                if [ "$profile" = j46-sync48-dac0 ]; then
                    sed -i -E '/<only_codec_p /,/<\/only_codec_p>/ {
                        /name="VBC_MUX_IIS0_PORT_DO_SEL"/s/IIS_DO_VAL_DAC1/IIS_DO_VAL_DAC0/
                        /name="VBC_IIS_TX0_WD_SEL"/s/WD_24BIT/WD_16BIT/
                    }' "$stage/audio-config/audio_route.xml"
                fi
                if [ "${profile#j46-sync48}" != "$profile" ]; then
                    sed -i -E '/<modem_(dl|ul) / {
                        s/channels="1"/channels="2"/
                        s/rate="8000"/rate="48000"/
                        s/period_size="160"/period_size="960"/
                    }' "$stage/audio-config/audio_pcm.xml"
                    grep -Eq '<modem_dl channels="2" rate="48000" period_size="960"' \
                        "$stage/audio-config/audio_pcm.xml"
                    grep -Eq '<modem_ul channels="2" rate="48000" period_size="960"' \
                        "$stage/audio-config/audio_pcm.xml"
                fi
                ;;
            normal-ap01)
                sed -i -E '/<playback>/,/<\/playback>/ {
                    /<mm_normal / {
                        s/device="3"/device="0"/
                        s/period_count="4"/period_count="16" start_threshold="7680"/
                    }
                }' \
                    "$stage/audio-config/audio_pcm.xml"
                sed -i -E '/<only_codec_p /,/<\/only_codec_p>/ s/(name="VBC_IIS_TX0_WD_SEL" val=")WD_24BIT"/\1WD_16BIT"/' \
                    "$stage/audio-config/audio_route.xml"
                grep -Eq '<mm_normal .*start_threshold="7680".*device="0"' "$stage/audio-config/audio_pcm.xml"
                grep -Eq 'name="VBC_IIS_TX0_WD_SEL" val="WD_16BIT"' "$stage/audio-config/audio_route.xml"
                ;;
            period320)
                sed -i -E '/<modem_(dl|ul) /s/period_size="160"/period_size="320"/' \
                    "$stage/audio-config/audio_pcm.xml"
                grep -Eq '<modem_dl .*period_size="320"' "$stage/audio-config/audio_pcm.xml"
                grep -Eq '<modem_ul .*period_size="320"' "$stage/audio-config/audio_pcm.xml"
                ;;
            *) exit 2 ;;
        esac
        stop_hal
        trap 'stop_hal && restore' EXIT
        "$mount_config" mount config
        : >"$marker"
        if [ "${profile#j46-i2s-}" != "$profile" ]; then
            echo 'ee1be9eff287249a6d14583647d5d21531ae7ed3bde9594941d89468286aa85e  /var/audio/audio_structure' | sha256sum -c -
            mkdir -p "$stage/audio-param" "$stage/audio-runtime"
            cp -a /etc/audio/audio_param/. "$stage/audio-param/"
            cp -a /var/audio/. "$stage/audio-runtime/"
            rm -f "$stage/audio-runtime/mmi.audio.ctrl" "$stage/audio-runtime/aploopback.pcm"
            cp "$stage/profile-i2s.xml" "$stage/audio-param/audio_structure.xml"
            cp "$stage/profile-i2s.xml" "$stage/audio-runtime/audio_structure.xml"
            cp "$stage/profile-i2s.bin" "$stage/audio-runtime/audio_structure"
            if [ "$profile" = j46-i2s-st ]; then
                echo 'a5078bd150fe0b920216b20a6145602b1dfad823771be15f2c3c3f1f0d3f79c8  /var/audio/dsp_vbc' | sha256sum -c -
                for folder in audio-param audio-runtime; do
                    cp "$stage/st-vbc.xml" "$stage/$folder/dsp_vbc.xml"
                    cp "$stage/st-audio.xml" "$stage/$folder/audio_structure.xml"
                done
                cp "$stage/st-audio.bin" "$stage/audio-runtime/audio_structure"
                cp "$stage/st-vbc.bin" "$stage/audio-runtime/dsp_vbc"
            fi
            if [ "$profile" = j46-i2s-tone ]; then
                cp "$stage/tone-audio.xml" "$stage/audio-param/audio_structure.xml"
                cp "$stage/tone-audio.xml" "$stage/audio-runtime/audio_structure.xml"
                cp "$stage/tone-audio.bin" "$stage/audio-runtime/audio_structure"
            fi
            for target in param runtime; do
                "$mount_config" mount "$target"
                : >"$marker-$target"
            done
        fi
        start_hal
        if [ "${profile#j46-i2s-}" != "$profile" ]; then
            sleep 2
            if [ "$profile" = j46-i2s-st ]; then
                echo '86b557fa1268c8457c6a42da2a8113405133de9190fdd94d43439cf6b5859bd6  /var/audio/audio_structure' | sha256sum -c -
                echo '22204ef2aab46397784530fdb28734d0de8f76303f1c143a58955acefde86a3d  /var/audio/dsp_vbc' | sha256sum -c -
                tinymix 'DSP VBC Profile Update' 1
            elif [ "$profile" = j46-i2s-tone ]; then
                echo 'df448e13cbef83b25c6b3e89db937e5738d6567c2619c9f19be27e125be1d8d9  /var/audio/audio_structure' | sha256sum -c -
            else
                echo 'd2e84bc630cdf541c5e931a0c835b03a52d5c55f1f8ba4ec3db84a63c2f7f903  /var/audio/audio_structure' | sha256sum -c -
            fi
            tinymix 'Audio Structure Profile Update' 1
        fi
        trap - EXIT
        grep -E '<modem_(dl|ul) ' "$config/audio_pcm.xml"
        sha256sum "$config/audio_pcm.xml" "$config/audio_route.xml"
        ;;
    restore)
        test -f "$marker"
        stop_hal
        restore
        ;;
    *) exit 2 ;;
esac
