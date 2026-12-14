package main

import (
	"context"
	"encoding/binary"
	"errors"
	"github.com/emiago/diago"
	"github.com/emiago/diago/media"
	"github.com/zaf/g711"
	"io"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

type Line struct {
	lock          *os.File
	id, num, dir  string
	owned, forced bool
	rx, tx        *exec.Cmd
	in            io.ReadCloser
	out           io.WriteCloser
	capture, play chan []byte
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
	l := &Line{lock: f, id: id, num: num, dir: "0", stop: stop, done: make(chan struct{}), capture: make(chan []byte, 3), play: make(chan []byte, 5)}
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
	l.wg.Add(2)
	go func() {
		defer l.wg.Done()
		defer close(l.done)
		for {
			buf := make([]byte, 640)
			if _, e := io.ReadFull(l.in, buf); e != nil {
				return
			}
			select {
			case l.capture <- buf:
			default:
			}
		}
	}()
	go func() {
		defer l.wg.Done()
		silent := make([]byte, 640)
		for ctx.Err() == nil {
			data := silent
			select {
			case data = <-l.play:
			default:
			}
			if _, e := l.out.Write(data); e != nil {
				l.stop()
				return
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
func (l *Line) bridge(ctx context.Context, m *diago.DialogMedia, host string, rec *callRecord) {
	var flow [2]bool
	if rec != nil {
		defer func() { rec.mediaStatus(flow) }()
	}
	var info diago.MediaProps
	keys := make(chan rune, 16)
	opts := []diago.AudioReaderOption{diago.WithAudioReaderMediaProps(&info), diago.WithAudioReaderJitterBuffer(media.RTPJitterBufferOptions{})}
	events := keypad(m, keys)
	r, e := m.AudioReader(append(opts, events...)...)
	if e != nil {
		return
	}
	w, e := m.AudioWriter()
	if e != nil {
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
	lineStatus.Store("通话中 · " + strings.ToUpper(info.Codec.Name))
	done := make(chan struct{})
	run, stop := context.WithCancel(ctx)
	var workers sync.WaitGroup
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
			if n > 0 && m.RTPPacketReader.PacketHeader.PayloadType == info.Codec.PayloadTypeRecv() {
				select {
				case l.play <- up(buf[:n], dec, &last):
					flow[0] = true
				case <-run.Done():
					return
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
	for {
		select {
		case <-run.Done():
			return
		case <-done:
			return
		case <-l.done:
			return
		case data := <-l.capture:
			if _, e = w.Write(down(data, enc)); e != nil {
				return
			}
			flow[1] = true
		}
	}
}
