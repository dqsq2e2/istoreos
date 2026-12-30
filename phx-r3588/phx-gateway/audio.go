package main

import (
	"context"
	"encoding/binary"
	"errors"
	"github.com/emiago/diago"
	"github.com/zaf/g711"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	pcmFrame16kSamples = 320 // 20 ms @ 16 kHz
	pcmFrame16kBytes   = pcmFrame16kSamples * 2
	pcmFrame8kSamples  = 160 // 20 ms @ 8 kHz
	aplayPrefillFrames = 5   // matches --buffer-size=1600 (5 * 320 frames = 100 ms)

	jbTargetSamples = pcmFrame8kSamples * 3  // 60 ms nominal jitter buffer
	jbHighSamples   = pcmFrame8kSamples * 5  // 100 ms gentle clock-drift trim threshold
	jbMaxSamples    = pcmFrame8kSamples * 10 // 200 ms burst fast-forward threshold
	jbMaxPackets    = 24
)

// 23-tap Kaiser-windowed (beta=5.5) linear-phase half-band FIR coefficients (Q15).
// Center tap h[0] = 16384 (0.5); even taps h[±2..±10] = 0; odd taps sum to 8192 -> exact DC gain 1.0.
// Passband 0..3 kHz <= 0.21 dB ripple; stopband >= 60 dB above 6 kHz.
var halfBandOdd = [6]int32{10214, -2880, 1216, -487, 151, -22}

type decimator16to8 struct {
	hist [22]int16
}

func clamp16(v int32) int16 {
	if v > 32767 {
		return 32767
	}
	if v < -32768 {
		return -32768
	}
	return int16(v)
}

func (d *decimator16to8) processBytes(pcm16k []byte, encode func(int16) byte) []byte {
	n16 := len(pcm16k) / 2
	if n16 < 2 {
		return nil
	}
	n8 := n16 / 2
	buf := make([]int16, 22+n16)
	copy(buf[:22], d.hist[:])
	for i := 0; i < n16; i++ {
		buf[22+i] = int16(binary.LittleEndian.Uint16(pcm16k[i*2:]))
	}
	out := make([]byte, n8)
	for i := 0; i < n8; i++ {
		c := 11 + i*2
		acc := int32(buf[c]) * 16384
		acc += halfBandOdd[0] * (int32(buf[c-1]) + int32(buf[c+1]))
		acc += halfBandOdd[1] * (int32(buf[c-3]) + int32(buf[c+3]))
		acc += halfBandOdd[2] * (int32(buf[c-5]) + int32(buf[c+5]))
		acc += halfBandOdd[3] * (int32(buf[c-7]) + int32(buf[c+7]))
		acc += halfBandOdd[4] * (int32(buf[c-9]) + int32(buf[c+9]))
		acc += halfBandOdd[5] * (int32(buf[c-11]) + int32(buf[c+11]))
		out[i] = encode(clamp16((acc + 16384) >> 15))
	}
	copy(d.hist[:], buf[len(buf)-22:])
	return out
}

type interpolator8to16 struct {
	hist [11]int16
}

func (u *interpolator8to16) processSamples(in8k []int16, dst []byte) []byte {
	n8 := len(in8k)
	if n8 == 0 {
		return dst[:0]
	}
	if cap(dst) < n8*4 {
		dst = make([]byte, n8*4)
	} else {
		dst = dst[:n8*4]
	}
	buf := make([]int16, 11+n8)
	copy(buf[:11], u.hist[:])
	copy(buf[11:], in8k)
	for i := 0; i < n8; i++ {
		// Group delay is 5.5 samples at 8 kHz (11 samples at 16 kHz).
		// Even output uses the exact delayed center sample; odd output uses the symmetric half-band taps.
		c := 5 + i
		binary.LittleEndian.PutUint16(dst[i*4:], uint16(buf[c]))
		acc := (halfBandOdd[0] * 2) * (int32(buf[c]) + int32(buf[c+1]))
		acc += (halfBandOdd[1] * 2) * (int32(buf[c-1]) + int32(buf[c+2]))
		acc += (halfBandOdd[2] * 2) * (int32(buf[c-2]) + int32(buf[c+3]))
		acc += (halfBandOdd[3] * 2) * (int32(buf[c-3]) + int32(buf[c+4]))
		acc += (halfBandOdd[4] * 2) * (int32(buf[c-4]) + int32(buf[c+5]))
		acc += (halfBandOdd[5] * 2) * (int32(buf[c-5]) + int32(buf[c+6]))
		binary.LittleEndian.PutUint16(dst[i*4+2:], uint16(clamp16((acc+16384)>>15)))
	}
	copy(u.hist[:], buf[len(buf)-11:])
	return dst
}

type playoutStats struct {
	rxPackets  uint64
	latePkts   uint64
	dupPkts    uint64
	plcFrames  uint64
	driftDrops uint64
	burstTrims uint64
	maxQueued  int
}

// playoutBuffer orders incoming RTP PCM frames by RTP timestamp, absorbs jitter,
// handles arbitrary ptime, conceals packet loss without hard-zero cutouts, and
// smoothly compensates clock skew against the hardware I2S2 playout clock.
type playoutBuffer struct {
	mu          sync.Mutex
	packets     map[uint32][]int16
	fifo        []int16
	hasStream   bool
	ssrc        uint32
	nextTS      uint32
	primed      bool
	waitTicks   int
	lastFrame   [pcmFrame8kSamples]int16
	lastOut     int16
	hasLast     bool
	lossRun     int
	wasSilent   bool
	interp      interpolator8to16
	stats       playoutStats
}

func newPlayoutBuffer() *playoutBuffer {
	return &playoutBuffer{
		packets:   make(map[uint32][]int16, jbMaxPackets),
		fifo:      make([]int16, 0, jbMaxSamples+pcmFrame8kSamples*2),
		wasSilent: true,
	}
}

func (b *playoutBuffer) reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	clear(b.packets)
	b.fifo = b.fifo[:0]
	b.hasStream = false
	b.primed = false
	b.waitTicks = 0
	b.lastOut = 0
	b.hasLast = false
	b.lossRun = 0
	b.wasSilent = true
	b.interp = interpolator8to16{}
	b.stats = playoutStats{}
}

func (b *playoutBuffer) snapshot() playoutStats {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.stats
}

func (b *playoutBuffer) push(ssrc uint32, ts uint32, marker bool, pcm []int16) {
	if len(pcm) == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stats.rxPackets++

	if !b.hasStream || ssrc != b.ssrc {
		clear(b.packets)
		b.hasStream = true
		b.ssrc = ssrc
		b.nextTS = ts
		if len(b.fifo) == 0 {
			b.primed = false
			b.waitTicks = 0
		}
	}

	diff := int32(ts - b.nextTS)
	if diff < -3200 || diff > 16000 {
		// Large discontinuity (DTX resume or remote stream reset).
		clear(b.packets)
		b.nextTS = ts
		if len(b.fifo) == 0 {
			b.primed = false
			b.waitTicks = 0
		}
		diff = 0
	} else if diff > 0 && marker && len(b.fifo) == 0 && len(b.packets) == 0 {
		b.nextTS = ts
		b.primed = false
		b.waitTicks = 0
		diff = 0
	}

	if diff < 0 {
		skip := int(-diff)
		if skip >= len(pcm) {
			b.stats.latePkts++
			return
		}
		pcm = pcm[skip:]
		ts += uint32(skip)
	}

	if _, dup := b.packets[ts]; dup {
		b.stats.dupPkts++
		return
	}
	if len(b.packets) >= jbMaxPackets {
		b.evictOldestLocked()
	}
	cp := make([]int16, len(pcm))
	copy(cp, pcm)
	b.packets[ts] = cp

	b.drainOrderedLocked()
	if len(b.fifo) > b.stats.maxQueued {
		b.stats.maxQueued = len(b.fifo)
	}
	if !b.primed && len(b.fifo) >= jbTargetSamples {
		b.primed = true
		b.waitTicks = 0
	}
}

func (b *playoutBuffer) evictOldestLocked() {
	var oldest uint32
	found := false
	for k := range b.packets {
		if !found || int32(k-oldest) < 0 {
			oldest = k
			found = true
		}
	}
	if found {
		delete(b.packets, oldest)
		b.stats.latePkts++
	}
}

func (b *playoutBuffer) drainOrderedLocked() {
	for {
		p, ok := b.packets[b.nextTS]
		if !ok {
			return
		}
		delete(b.packets, b.nextTS)
		b.fifo = append(b.fifo, p...)
		b.nextTS += uint32(len(p))
	}
}

func (b *playoutBuffer) earliestWaitingLocked() (uint32, bool) {
	var minTS uint32
	found := false
	for k := range b.packets {
		if int32(k-b.nextTS) <= 0 {
			delete(b.packets, k)
			b.stats.latePkts++
			continue
		}
		if !found || int32(k-minTS) < 0 {
			minTS = k
			found = true
		}
	}
	return minTS, found
}

// concealFrame writes a C0-continuous attenuated PLC frame into dst (len == pcmFrame8kSamples).
func (b *playoutBuffer) concealFrameLocked(dst []int16) {
	if !b.hasLast || b.lossRun >= 4 {
		clear(dst)
		b.wasSilent = true
		return
	}
	n := len(dst)
	switch b.lossRun {
	case 1:
		// Time-reversed repetition preserves exact boundary continuity at sample 0
		// (dst[0] = lastFrame[n-1]) and matches local formant energy.
		for i := 0; i < n; i++ {
			gain := 0.90 - 0.15*float64(i)/float64(n)
			dst[i] = clamp16(int32(float64(b.lastFrame[n-1-i]) * gain))
		}
	case 2:
		// Forward repetition continues from lastFrame[0] (matching end of case 1).
		for i := 0; i < n; i++ {
			gain := 0.70 - 0.30*float64(i)/float64(n)
			dst[i] = clamp16(int32(float64(b.lastFrame[i]) * gain))
		}
	default:
		// Smooth fade to zero over frame 3.
		for i := 0; i < n; i++ {
			gain := 0.40 * (1.0 - float64(i)/float64(n))
			dst[i] = clamp16(int32(float64(b.lastFrame[n-1-i]) * gain))
		}
	}
}

func (b *playoutBuffer) pull8k(dst []int16) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.pull8kLocked(dst)
}

func (b *playoutBuffer) pull8kLocked(dst []int16) bool {
	if !b.hasStream {
		clear(dst)
		return false
	}

	if !b.primed {
		if len(b.fifo) >= jbTargetSamples {
			b.primed = true
			b.waitTicks = 0
		} else if len(b.fifo) > 0 || len(b.packets) > 0 {
			b.waitTicks++
			if b.waitTicks >= 3 {
				b.primed = true
				b.waitTicks = 0
			} else {
				clear(dst)
				return false
			}
		} else {
			clear(dst)
			return false
		}
	}

	// If fifo ran dry while newer packets are waiting behind a missing gap:
	// - sub-frame gaps (< 20 ms, e.g. 10 ms ptime) or long outages after 2 PLC
	//   frames advance straight to the waiting packet;
	// - 1-2 missing 20 ms frames emit smooth PLC for this slot while advancing
	//   nextTS by one frame so the timeline and jitter-buffer depth stay intact.
	if len(b.fifo) < pcmFrame8kSamples && len(b.packets) > 0 {
		if minTS, ok := b.earliestWaitingLocked(); ok {
			gap := int32(minTS - b.nextTS)
			if gap < pcmFrame8kSamples || (len(b.fifo) == 0 && b.lossRun >= 2) {
				b.nextTS = minTS
				b.drainOrderedLocked()
			} else if len(b.fifo) == 0 {
				b.lossRun++
				b.stats.plcFrames++
				b.concealFrameLocked(dst)
				b.lastOut = dst[len(dst)-1]
				b.nextTS += pcmFrame8kSamples
				b.drainOrderedLocked()
				return true
			}
		}
	}

	// Burst / clock-skew queue control.
	if len(b.fifo) > jbMaxSamples {
		drop := len(b.fifo) - jbTargetSamples
		if drop > 0 && drop < len(b.fifo) {
			// Crossfade 32 samples (4 ms) across the cut to prevent clicks.
			fade := min(32, min(drop, len(b.fifo)-drop))
			for i := 0; i < fade; i++ {
				w := int32(i)
				oldS := int32(b.fifo[i])
				newS := int32(b.fifo[drop+i])
				b.fifo[drop+i] = clamp16((oldS*(int32(fade)-w) + newS*w) / int32(fade))
			}
			b.fifo = append(b.fifo[:0], b.fifo[drop:]...)
			b.stats.burstTrims++
		}
	}

	// Gentle 1-sample drift trim when queue sits above high water mark.
	if len(b.fifo) >= jbHighSamples && len(b.fifo) > pcmFrame8kSamples {
		// Remove 1 sample at the flattest point inside this 20 ms window.
		best := 0
		bestDiff := int32(1 << 30)
		for i := 0; i < pcmFrame8kSamples; i++ {
			d := int32(b.fifo[i+1]) - int32(b.fifo[i])
			if d < 0 {
				d = -d
			}
			if d < bestDiff {
				bestDiff = d
				best = i
			}
		}
		copy(dst[:best], b.fifo[:best])
		copy(dst[best:], b.fifo[best+1:pcmFrame8kSamples+1])
		b.fifo = append(b.fifo[:0], b.fifo[pcmFrame8kSamples+1:]...)
		b.stats.driftDrops++
		b.finishPlayedFrameLocked(dst)
		return true
	}

	if len(b.fifo) >= pcmFrame8kSamples {
		copy(dst, b.fifo[:pcmFrame8kSamples])
		b.fifo = append(b.fifo[:0], b.fifo[pcmFrame8kSamples:]...)
		b.finishPlayedFrameLocked(dst)
		return true
	}

	if len(b.fifo) > 0 {
		// Partial frame (e.g. odd ptime): take available samples and smoothly fade tail.
		have := len(b.fifo)
		copy(dst[:have], b.fifo)
		b.fifo = b.fifo[:0]
		tail := int32(dst[have-1])
		rem := pcmFrame8kSamples - have
		for i := 0; i < rem; i++ {
			dst[have+i] = clamp16(tail * int32(rem-i) / int32(rem))
		}
		b.finishPlayedFrameLocked(dst)
		return true
	}

	// Real underrun / packet loss: conceal smoothly instead of hard-zero chopping.
	b.lossRun++
	b.stats.plcFrames++
	b.concealFrameLocked(dst)
	b.lastOut = dst[len(dst)-1]
	if b.lossRun >= 4 {
		b.primed = false
		b.waitTicks = 0
		return false
	}
	return true
}

func (b *playoutBuffer) finishPlayedFrameLocked(dst []int16) {
	if b.wasSilent {
		// 2 ms linear fade-in from silence prevents startup clicks.
		for i := 0; i < 16 && i < len(dst); i++ {
			dst[i] = clamp16(int32(dst[i]) * int32(i+1) / 16)
		}
		b.wasSilent = false
	} else if b.lossRun > 0 {
		// 2 ms crossfade from the last PLC output sample prevents recovery clicks.
		prev := int32(b.lastOut)
		for i := 0; i < 16 && i < len(dst); i++ {
			dst[i] = clamp16((prev*int32(16-i) + int32(dst[i])*int32(i+1)) / 17)
		}
	}
	copy(b.lastFrame[:], dst)
	b.lastOut = dst[len(dst)-1]
	b.hasLast = true
	b.lossRun = 0
}

func (b *playoutBuffer) pull16kBytes(dst []byte) []byte {
	var frame8 [pcmFrame8kSamples]int16
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pull8kLocked(frame8[:])
	return b.interp.processSamples(frame8[:], dst)
}

type Line struct {
	lock          *os.File
	id, num, dir  string
	owned, forced bool
	rx, tx        *exec.Cmd
	in            io.ReadCloser
	out           io.WriteCloser
	capture, play chan []byte
	jb            *playoutBuffer
	bridged       atomic.Bool
	captureDrops  atomic.Uint64
	stop          context.CancelFunc
	done          chan struct{}
	wg            sync.WaitGroup
}

func modem(cmd string) bool {
	v, e := shell(5, "env", "HOME="+stage, stage+"/adb", "-P", "5038", "shell", "( "+cmd+" ) && echo PHX_OK")
	return e == nil && strings.HasSuffix(v, "PHX_OK")
}
func (l *Line) owns(c clcc) bool {
	return c.id != "" && (l.id == "" || l.id == c.id) && c.dir == l.dir && normalize(c.number) == normalize(l.num)
}
func (l *Line) close() {
	defer l.lock.Close()
	lineStatus.Store("正在释放线路")
	defer lineStatus.Store("空闲")
	if l.owned {
		for i := 0; i < 4; i++ {
			c, e := current()
			if e == nil && l.owns(c) {
				at("AT+CHUP")
				time.Sleep(750 * time.Millisecond)
			} else if e == nil && c.id == "" {
				if l.forced {
					at("AT+CMODE=0")
					time.Sleep(time.Second)
				}
				modem(`set -e; for f in /proc/asound/card0/pcm5[pc]/sub0/status; do grep -qx closed "$f"; done; tinymix SYS_IIS0 vbc_iis0; tinymix SYS_IIS1 vbc_iis0; tinymix 74 disable; tinymix 78 disable; sh /tmp/phx-j46-bench/j46-split.sh line restore`)
				break
			} else {
				time.Sleep(250 * time.Millisecond)
			}
		}
	}
	l.stop()
	if l.in != nil {
		l.in.Close()
	}
	if l.out != nil {
		l.out.Close()
	}
	l.wg.Wait()
	for _, p := range []*exec.Cmd{l.rx, l.tx} {
		if p != nil && p.Process != nil {
			p.Wait()
		}
	}
}
func openLine(parent context.Context, id, num string, wait int, dialing func() context.CancelFunc) (*Line, error) {
	f, e := lock(stage + "/line.lock")
	if e != nil {
		return nil, e
	}
	ctx, stop := context.WithCancel(context.Background())
	l := &Line{
		lock:    f,
		id:      id,
		num:     num,
		dir:     "0",
		stop:    stop,
		done:    make(chan struct{}),
		capture: make(chan []byte, 16),
		play:    make(chan []byte, 16),
		jb:      newPlayoutBuffer(),
	}
	ok := false
	defer func() {
		if !ok {
			l.close()
		}
	}()
	if _, e = shell(6, "sh", stage+"/j46-line.sh", "status"); e != nil {
		return nil, errors.New("语音通道未就绪")
	}
	ims, e := at("AT+CIREG?")
	if e != nil || !regexp.MustCompile(`\+CIREG:\s*\d,1(,|\s)`).MatchString(ims) {
		return nil, errors.New("IMS 未注册")
	}
	mode, e := at("AT+CMODE?")
	loop, le := at("AT+DEBUGLOOP?")
	if e != nil || le != nil || !strings.Contains(mode, "+CMODE:0") || !strings.Contains(loop, "+LOOP:0") || !modem("test ! -d /sys/module/fm650_media_fifo") {
		return nil, busy
	}
	pcm := func(name string) *exec.Cmd {
		p := exec.CommandContext(ctx, name, "-q", "-D", "j46", "-c1", "-r16000", "-f", "S16_LE", "-t", "raw", "--period-size=320", "--buffer-size=1600")
		p.Env = append(os.Environ(), "ALSA_CONFIG_PATH="+stage+"/j46-alsa.conf")
		return p
	}
	l.rx = pcm("arecord")
	l.tx = pcm("aplay")
	l.in, e = l.rx.StdoutPipe()
	if e != nil {
		return nil, e
	}
	l.out, e = l.tx.StdinPipe()
	if e != nil {
		return nil, e
	}
	if l.rx.Start() != nil || l.tx.Start() != nil {
		return nil, errors.New("无法打开语音通道")
	}

	// Pre-fill exactly one ALSA playback buffer (5 * 20 ms = 100 ms) so aplay
	// enters state: RUNNING immediately without flooding the 64 KiB Linux pipe.
	silent := make([]byte, pcmFrame16kBytes)
	for i := 0; i < aplayPrefillFrames; i++ {
		if _, e = l.out.Write(silent); e != nil {
			return nil, errors.New("语音通道启动失败")
		}
	}

	// Hardware-clock-locked 1:1 duplex pump: arecord and aplay share RK3588 I2S2
	// BCLK/LRCK (0 ppm drift), so writing exactly one 640-byte TX frame per
	// captured 640-byte RX frame keeps pipe backlog at 0 bytes and eliminates
	// Linux 4 KiB pipe-page burst chopping completely.
	l.wg.Add(1)
	go func() {
		defer l.wg.Done()
		defer close(l.done)
		txBuf := make([]byte, pcmFrame16kBytes)
		for ctx.Err() == nil {
			rxBuf := make([]byte, pcmFrame16kBytes)
			if _, e := io.ReadFull(l.in, rxBuf); e != nil {
				return
			}
			var outFrame []byte
			if l.bridged.Load() {
				outFrame = l.jb.pull16kBytes(txBuf)
			} else {
				outFrame = silent
			}
			if _, e := l.out.Write(outFrame); e != nil {
				l.stop()
				return
			}
			if l.bridged.Load() {
				select {
				case l.capture <- rxBuf:
				default:
					l.captureDrops.Add(1)
				}
			}
		}
	}()

	if !pause(parent, 650*time.Millisecond) {
		return nil, busy
	}
	for _, ch := range []string{"p", "c"} {
		if !strings.Contains(read("/proc/asound/PCM/pcm0"+ch+"/sub0/status"), "state: RUNNING") {
			return nil, errors.New("语音通道启动失败")
		}
	}
	c, e := current()
	if e != nil || parent.Err() != nil {
		return nil, busy
	}
	if id != "" {
		l.dir = "1"
		if !l.owns(c) || c.state != "4" {
			return nil, busy
		}
		l.owned = true
		_, e = at("ATA")
	} else {
		if c.id != "" || !phone.MatchString(num) {
			return nil, busy
		}
		l.owned = true
		_, e = at("ATD" + num + ";")
	}
	if e != nil {
		return nil, e
	}
	stopRinging := func() {}
	if id == "" && dialing != nil {
		stopRinging = dialing()
	}
	defer stopRinging()
	if wait == 0 {
		wait = 45
	}
	deadline := time.Now().Add(time.Duration(wait) * time.Second)
	for j := 0; time.Now().Before(deadline); j++ {
		if !pause(parent, 500*time.Millisecond) {
			return nil, busy
		}
		c, e = current()
		if e != nil {
			continue
		}
		if l.owns(c) {
			l.id = c.id
			if c.state == "0" {
				stopRinging()
				break
			}
		} else if c.id != "" || j > 5 {
			return nil, errors.New("呼叫未接通")
		}
	}
	if e != nil || !l.owns(c) || c.state != "0" {
		return nil, errors.New("接听超时")
	}
	const fe = `grep -qx 'state: RUNNING' /proc/asound/card0/pcm5c/sub0/status && grep -qx 'state: RUNNING' /proc/asound/card0/pcm5p/sub0/status`
	if !modem(fe) {
		v, e := at("AT+CMODE?")
		if e == nil && strings.Contains(v, "+CMODE:0") {
			l.forced = true
			if _, e = at("AT+CMODE=2"); e != nil {
				return nil, e
			}
			pause(parent, 1400*time.Millisecond)
		}
	}
	if !modem(fe + ` && tinymix SYS_IIS0 | grep -q agcp_iis0 && tinymix SYS_IIS1 | grep -q agcp_iis0 && /tmp/phx-j46-bench/pcm-hal-control voice_volume=4`) {
		return nil, errors.New("模组音频路由未启动")
	}
	ok = true
	return l, nil
}

// Each 20 ms block contains 320 signed little-endian J46 samples or 160 G.711 bytes.
// Retained for compatibility with unit tests; live calls use stateful half-band FIR filters.
func down(p []byte, encode func(int16) byte) []byte {
	b := make([]byte, len(p)/4)
	for i := range b {
		a := int16(binary.LittleEndian.Uint16(p[i*4:]))
		z := int16(binary.LittleEndian.Uint16(p[i*4+2:]))
		b[i] = encode(int16((int(a) + int(z)) / 2))
	}
	return b
}
func up(p []byte, decode func(byte) int16, last *int16) []byte {
	b := make([]byte, len(p)*4)
	for i, v := range p {
		s := decode(v)
		binary.LittleEndian.PutUint16(b[i*4:], uint16((int(s)+int(*last))/2))
		binary.LittleEndian.PutUint16(b[i*4+2:], uint16(s))
		*last = s
	}
	return b
}

func (l *Line) drainCapture() {
	for {
		select {
		case <-l.capture:
		default:
			return
		}
	}
}

func (l *Line) bridge(ctx context.Context, m *diago.DialogMedia, host string, rec *callRecord) {
	var flow [2]bool
	if rec != nil {
		defer func() { rec.mediaStatus(flow) }()
	}
	var info diago.MediaProps
	keys := make(chan rune, 16)
	// Read raw RTP directly without diago's 20-packet one-shot-timer jitter buffer;
	// our playoutBuffer is synchronized directly to the RK3588 I2S2 hardware clock.
	opts := []diago.AudioReaderOption{diago.WithAudioReaderMediaProps(&info)}
	events := keypad(m, keys)
	r, e := m.AudioReader(append(opts, events...)...)
	if e != nil {
		return
	}
	if _, e = m.AudioWriter(); e != nil {
		return
	}
	if peer, _, _ := net.SplitHostPort(info.Raddr); peer != host {
		return
	}
	enc, dec := g711.EncodeAlawFrame, g711.DecodeAlawFrame
	if info.Codec.PayloadType == 0 {
		enc, dec = g711.EncodeUlawFrame, g711.DecodeUlawFrame
	} else if info.Codec.PayloadType != 8 {
		return
	}

	// Disable diago's wall-clock ticker so hardware-paced arecord drives RTP TX directly.
	pw := m.RTPPacketWriter
	pw.ClockDisable()

	if l.jb != nil {
		l.jb.reset()
		l.drainCapture()
		l.captureDrops.Store(0)
		l.bridged.Store(true)
		defer func() {
			l.bridged.Store(false)
			l.jb.reset()
		}()
	}

	lineStatus.Store("通话中 · " + strings.ToUpper(info.Codec.Name))
	done := make(chan struct{})
	run, stop := context.WithCancel(ctx)
	var workers sync.WaitGroup
	var txPackets uint64
	if l.jb != nil {
		defer func() {
			st := l.jb.snapshot()
			log.Printf("SIP media summary codec=%s rx=%d tx=%d late=%d dup=%d plc=%d drift=%d trim=%d maxq=%d capdrop=%d",
				strings.ToUpper(info.Codec.Name), st.rxPackets, txPackets, st.latePkts, st.dupPkts, st.plcFrames, st.driftDrops, st.burstTrims, st.maxQueued, l.captureDrops.Load())
		}()
	}
	if len(events) > 0 {
		workers.Add(1)
		go func() { defer workers.Done(); l.sendKeys(run, keys) }()
	}
	workers.Add(2)
	defer func() { stop(); m.StopRTP(1, 0); workers.Wait() }()
	go func() {
		defer workers.Done()
		defer close(done)
		buf := make([]byte, 2048)
		var last int16
		for run.Err() == nil {
			n, e := r.Read(buf)
			if e != nil {
				return
			}
			hdr := m.RTPPacketReader.PacketHeader
			if n > 0 && hdr.PayloadType == info.Codec.PayloadTypeRecv() {
				if l.jb != nil {
					pcm8 := make([]int16, n)
					for i := 0; i < n; i++ {
						pcm8[i] = dec(buf[i])
					}
					l.jb.push(hdr.SSRC, hdr.Timestamp, hdr.Marker, pcm8)
					flow[0] = true
				} else {
					out := up(buf[:n], dec, &last)
					select {
					case l.play <- out:
						flow[0] = true
					case <-run.Done():
						return
					}
				}
			}
		}
	}()
	go func() {
		defer workers.Done()
		defer stop()
		miss := 0
		for pause(run, time.Second) {
			c, e := current()
			if e != nil {
				miss++
				if miss < 4 {
					continue
				}
				return
			}
			miss = 0
			if !l.owns(c) || c.state != "0" {
				return
			}
		}
	}()

	var decim decimator16to8
	var lastDrops uint64
	firstTX := true
	for {
		select {
		case <-run.Done():
			return
		case <-done:
			return
		case <-l.done:
			return
		case data := <-l.capture:
			if drops := l.captureDrops.Load(); drops > lastDrops {
				pw.DelayTimestamp(uint32((drops - lastDrops) * pcmFrame8kSamples))
				lastDrops = drops
			}
			payload := decim.processBytes(data, enc)
			if len(payload) == 0 {
				continue
			}
			if _, e = pw.WriteSamples(payload, uint32(len(payload)), firstTX, info.Codec.PayloadType); e != nil {
				return
			}
			firstTX = false
			txPackets++
			flow[1] = true
		}
	}
}
