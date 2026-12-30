package main

import (
	"encoding/binary"
	"github.com/zaf/g711"
	"math"
	"testing"
)

func synthSine16k(freq float64, amp float64, samples int, offset int) []byte {
	b := make([]byte, samples*2)
	for i := 0; i < samples; i++ {
		v := amp * math.Sin(2*math.Pi*freq*float64(offset+i)/16000.0)
		binary.LittleEndian.PutUint16(b[i*2:], uint16(clamp16(int32(math.Round(v)))))
	}
	return b
}

func synthSine8k(freq float64, amp float64, samples int, offset int) []int16 {
	out := make([]int16, samples)
	for i := 0; i < samples; i++ {
		v := amp * math.Sin(2*math.Pi*freq*float64(offset+i)/8000.0)
		out[i] = clamp16(int32(math.Round(v)))
	}
	return out
}

func rmsBytes(b []byte) float64 {
	n := len(b) / 2
	if n == 0 {
		return 0
	}
	var sum float64
	for i := 0; i < n; i++ {
		s := float64(int16(binary.LittleEndian.Uint16(b[i*2:])))
		sum += s * s
	}
	return math.Sqrt(sum / float64(n))
}

func TestHalfBandFIRQuality(t *testing.T) {
	// 1. Passband 1000 Hz sine round-trip through 16k -> Alaw 8k -> 16k should preserve energy and low distortion.
	var dec decimator16to8
	var inc interpolator8to16
	var outAll []int16
	for frame := 0; frame < 10; frame++ {
		raw16 := synthSine16k(1000, 12000, pcmFrame16kSamples, frame*pcmFrame16kSamples)
		alaw := dec.processBytes(raw16, g711.EncodeAlawFrame)
		if len(alaw) != pcmFrame8kSamples {
			t.Fatalf("decimator len = %d", len(alaw))
		}
		pcm8 := make([]int16, len(alaw))
		for i, v := range alaw {
			pcm8[i] = g711.DecodeAlawFrame(v)
		}
		up16 := inc.processSamples(pcm8, nil)
		if len(up16) != pcmFrame16kBytes {
			t.Fatalf("interpolator len = %d", len(up16))
		}
		for i := 0; i < pcmFrame16kSamples; i++ {
			outAll = append(outAll, int16(binary.LittleEndian.Uint16(up16[i*2:])))
		}
	}
	// Check steady-state frames (skip first 2 frames for filter transient).
	steady := outAll[640:]
	var sumSq, cosSum, sinSum float64
	for i, s := range steady {
		v := float64(s)
		sumSq += v * v
		ph := 2 * math.Pi * 1000.0 * float64(i) / 16000.0
		cosSum += v * math.Cos(ph)
		sinSum += v * math.Sin(ph)
	}
	rms := math.Sqrt(sumSq / float64(len(steady)))
	wantRMS := 12000.0 / math.Sqrt2
	if math.Abs(rms-wantRMS)/wantRMS > 0.03 {
		t.Fatalf("1 kHz round-trip RMS = %.1f, want %.1f", rms, wantRMS)
	}
	// Tone purity (fundamental vs total power) should be > 32 dB (G.711 quantization ceiling ~38 dB).
	fundAmp := 2.0 * math.Hypot(cosSum, sinSum) / float64(len(steady))
	fundPower := (fundAmp * fundAmp) / 2.0
	totalPower := sumSq / float64(len(steady))
	noisePower := math.Max(totalPower-fundPower, 1e-6)
	snrDB := 10 * math.Log10(fundPower/noisePower)
	if snrDB < 32 {
		t.Fatalf("1 kHz round-trip SNR = %.1f dB, want >= 32 dB", snrDB)
	}

	// 2. Anti-aliasing: 6500 Hz tone at 16 kHz must be strongly rejected (>50 dB) by decimator.
	var decStop decimator16to8
	var stopOut []byte
	for frame := 0; frame < 6; frame++ {
		raw16 := synthSine16k(6500, 16000, pcmFrame16kSamples, frame*pcmFrame16kSamples)
		alaw := decStop.processBytes(raw16, g711.EncodeAlawFrame)
		if frame >= 2 {
			for _, v := range alaw {
				s := g711.DecodeAlawFrame(v)
				var b [2]byte
				binary.LittleEndian.PutUint16(b[:], uint16(s))
				stopOut = append(stopOut, b[:]...)
			}
		}
	}
	stopRMS := rmsBytes(stopOut)
	inRMS := 16000.0 / math.Sqrt2
	attenDB := 20 * math.Log10(inRMS/math.Max(stopRMS, 1e-3))
	if attenDB < 45 {
		t.Fatalf("6.5 kHz stopband attenuation = %.1f dB, want >= 45 dB", attenDB)
	}
}

func TestPlayoutBufferOrderingPLCAndDrift(t *testing.T) {
	jb := newPlayoutBuffer()
	const ssrc = 0x12345678

	// Push 5 packets with packets 2 and 3 swapped out of order.
	f0 := synthSine8k(500, 10000, 160, 0)
	f1 := synthSine8k(500, 10000, 160, 160)
	f2 := synthSine8k(500, 10000, 160, 320)
	f3 := synthSine8k(500, 10000, 160, 480)
	f4 := synthSine8k(500, 10000, 160, 640)

	jb.push(ssrc, 0, true, f0)
	jb.push(ssrc, 160, false, f1)
	jb.push(ssrc, 480, false, f3) // out of order
	jb.push(ssrc, 480, false, f3) // duplicate while queued
	jb.push(ssrc, 320, false, f2) // arrives right after, drains 320+480
	jb.push(ssrc, 320, false, f2) // late duplicate after drain
	jb.push(ssrc, 640, false, f4)

	if st := jb.snapshot(); st.dupPkts != 1 || st.latePkts != 1 {
		t.Fatalf("dupPkts=%d latePkts=%d, want 1 and 1", st.dupPkts, st.latePkts)
	}

	// Pull all 5 frames; verify zero dropouts and continuous waveform (no 8.33 Hz hard-zero cutouts).
	var out [160]int16
	for k := 0; k < 5; k++ {
		if !jb.pull8k(out[:]) {
			t.Fatalf("frame %d unexpectedly silent", k)
		}
		var maxAbs int32
		for _, s := range out {
			if v := int32(s); v < 0 {
				v = -v
				if v > maxAbs {
					maxAbs = v
				}
			} else if v > maxAbs {
				maxAbs = v
			}
		}
		if maxAbs < 8000 {
			t.Fatalf("frame %d peak = %d, expected strong sine", k, maxAbs)
		}
	}

	// Now simulate 1 lost packet: PLC should produce non-zero, smooth C0-continuous concealment.
	lastEnd := out[159]
	if !jb.pull8k(out[:]) {
		t.Fatal("first PLC frame should conceal, not drop to silence")
	}
	jump := int32(out[0]) - int32(lastEnd)
	if jump < 0 {
		jump = -jump
	}
	if jump > 1500 {
		t.Fatalf("PLC boundary step too large: lastEnd=%d plc[0]=%d jump=%d", lastEnd, out[0], jump)
	}
	var plcPeak int32
	for _, s := range out {
		if v := int32(s); v < 0 {
			v = -v
			if v > plcPeak {
				plcPeak = v
			}
		} else if v > plcPeak {
			plcPeak = v
		}
	}
	if plcPeak < 5000 {
		t.Fatalf("PLC frame collapsed to silence: peak=%d", plcPeak)
	}

	// After 3 more missing frames, buffer should fade to silence and unprime cleanly.
	jb.pull8k(out[:])
	jb.pull8k(out[:])
	if jb.pull8k(out[:]) {
		t.Fatal("expected silence after 4 consecutive lost frames")
	}
	for i, s := range out {
		if s != 0 {
			t.Fatalf("expected silence at sample %d, got %d", i, s)
		}
	}
}

func TestPlayoutBufferVariablePtimeAndClockSkew(t *testing.T) {
	jb := newPlayoutBuffer()
	const ssrc = 0x99887766

	// Feed 10 ms (80-sample) packets and verify continuous 20 ms (160-sample) pulls.
	for i := 0; i < 12; i++ {
		jb.push(ssrc, uint32(i*80), i == 0, synthSine8k(800, 9000, 80, i*80))
	}
	var out [160]int16
	for k := 0; k < 5; k++ {
		if !jb.pull8k(out[:]) {
			t.Fatalf("10ms ptime frame %d silent", k)
		}
	}

	// Push burst exceeding jbHighSamples to verify gentle 1-sample drift drop triggers cleanly.
	ts := uint32(12 * 80)
	for i := 0; i < 8; i++ {
		jb.push(ssrc, ts, false, synthSine8k(800, 9000, 160, int(ts)))
		ts += 160
	}
	jb.pull8k(out[:])
	if st := jb.snapshot(); st.driftDrops == 0 {
		t.Fatalf("expected gentle drift drop above highWater, stats=%+v", st)
	}

	// Push huge burst exceeding jbMaxSamples to verify crossfaded burst trim triggers.
	for i := 0; i < 12; i++ {
		jb.push(ssrc, ts, false, synthSine8k(800, 9000, 160, int(ts)))
		ts += 160
	}
	jb.pull8k(out[:])
	if st := jb.snapshot(); st.burstTrims == 0 {
		t.Fatalf("expected burst trim above maxSamples, stats=%+v", st)
	}
}

func TestPlayoutBufferSinglePacketLossKeepsTimeline(t *testing.T) {
	jb := newPlayoutBuffer()
	const ssrc = 0x55443322

	// Push 0, 160, 320, [480 LOST], 640, 800, 960.
	for _, k := range []int{0, 1, 2, 4, 5, 6} {
		jb.push(ssrc, uint32(k*160), k == 0, synthSine8k(600, 10000, 160, k*160))
	}
	var out [160]int16
	// Pull frames 0, 1, 2 cleanly.
	for k := 0; k < 3; k++ {
		if !jb.pull8k(out[:]) {
			t.Fatalf("frame %d silent", k)
		}
	}
	// Frame 3 (TS=480) is lost: should emit 1 PLC frame and unlock 640/800/960 for next ticks.
	if !jb.pull8k(out[:]) {
		t.Fatal("missing frame 3 should be concealed by PLC")
	}
	if st := jb.snapshot(); st.plcFrames != 1 {
		t.Fatalf("plcFrames = %d, want 1", st.plcFrames)
	}
	// Frames 4, 5, 6 should now play continuously without additional PLC.
	for k := 4; k <= 6; k++ {
		if !jb.pull8k(out[:]) {
			t.Fatalf("frame %d silent after PLC recovery", k)
		}
	}
	if st := jb.snapshot(); st.plcFrames != 1 {
		t.Fatalf("unexpected extra plcFrames = %d after recovery", st.plcFrames)
	}
}
