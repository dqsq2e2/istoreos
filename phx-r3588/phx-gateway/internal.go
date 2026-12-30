package main

import (
	"context"
	"github.com/emiago/diago"
	"github.com/emiago/diago/media"
	"github.com/zaf/g711"
	"net"
	"strings"
	"sync"
	"time"
)

// A registered extension always stays on SIP, including offline or disabled destinations.
func internalCall(ctx context.Context, dg *diago.Diago, reg *registrar, d *diago.DialogServerSession, from, num string, timeout int, rec *callRecord) {
	if reg.snapshot()[num] == "" {
		rec.Result = "分机离线"
		d.Respond(480, "Unavailable", nil)
		return
	}
	if !reserve() {
		rec.Result = "线路忙"
		d.Respond(486, "Busy Here", nil)
		return
	}
	defer active.Store(false)
	defer lineStatus.Store("空闲")
	lineStatus.Store("分机互拨 · 振铃")
	d.Ringing()
	call, end := context.WithTimeout(ctx, time.Hour)
	defer end()
	stop := context.AfterFunc(d.Context(), end)
	defer stop()
	ring, cancel := context.WithTimeout(call, time.Duration(timeout)*time.Second)
	rec.ringing(ring)
	peer := fork(ring, dg, reg, num, from, true)
	cancel()
	if peer.d == nil {
		if peer.declined {
			rec.Result = "分机拒接"
			d.Respond(486, "Busy Here", nil)
		} else {
			d.Respond(480, "Unavailable", nil)
		}
		return
	}
	defer peer.close()
	if call.Err() != nil {
		return
	}
	m, e := d.Answer(diago.AnswerOptions{})
	if e != nil {
		return
	}
	defer hangup(d)
	rec.connected()
	lineStatus.Store("分机通话中")
	host, _, _ := net.SplitHostPort(d.InviteRequest.Source())
	relay(call, m, host, peer.m, peer.peer, peer.d.Context(), rec)
}
func relay(ctx context.Context, a *diago.DialogMedia, hostA string, b *diago.DialogMedia, hostB string, other context.Context, rec *callRecord) {
	var flow [2]bool
	defer func() { rec.mediaStatus(flow) }()
	var x, y diago.MediaProps
	ar, e := a.AudioReader(diago.WithAudioReaderMediaProps(&x))
	if e != nil {
		return
	}
	br, e := b.AudioReader(diago.WithAudioReaderMediaProps(&y))
	if e != nil {
		return
	}
	ax, _, _ := net.SplitHostPort(x.Raddr)
	by, _, _ := net.SplitHostPort(y.Raddr)
	if ax != hostA || by != hostB {
		return
	}
	if _, e = a.AudioWriter(); e != nil {
		return
	}
	if _, e = b.AudioWriter(); e != nil {
		return
	}
	a.RTPPacketWriter.ClockDisable()
	b.RTPPacketWriter.ClockDisable()
	done := make(chan struct{}, 2)
	var workers sync.WaitGroup
	defer func() { a.StopRTP(0, 0); b.StopRTP(0, 0); workers.Wait() }()
	for i := 0; i < 2; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			defer func() { done <- struct{}{} }()
			reader, writer, src, in, out := ar, b.RTPPacketWriter, a, x.Codec, y.Codec
			if i == 1 {
				reader, writer, src, in, out = br, a.RTPPacketWriter, b, y.Codec, x.Codec
			}
			buf := make([]byte, 2048)
			first := true
			for ctx.Err() == nil && other.Err() == nil {
				n, err := reader.Read(buf)
				if err != nil {
					return
				}
				if n == 0 || src.RTPPacketReader.PacketHeader.PayloadType != in.PayloadTypeRecv() {
					continue
				}
				if in.PayloadType != out.PayloadType {
					convert := g711.Alaw2UlawFrame
					if in.PayloadType == 0 {
						convert = g711.Ulaw2AlawFrame
					}
					for j := 0; j < n; j++ {
						buf[j] = convert(buf[j])
					}
				}
				marker := first || src.RTPPacketReader.PacketHeader.Marker
				if _, err = writer.WriteSamples(buf[:n], uint32(n), marker, out.PayloadType); err != nil {
					return
				}
				first = false
				flow[i] = true
			}
		}()
	}
	select {
	case <-ctx.Done():
	case <-other.Done():
	case <-done:
	}
}
func keypad(m *diago.DialogMedia, keys chan<- rune) []diago.AudioReaderOption {
	for _, c := range m.MediaSession().CommonCodecs() {
		if c.Matches(media.CodecTelephoneEvent8000) {
			dtmf := &diago.DTMFReader{}
			dtmf.OnDTMF(func(key rune) error {
				if strings.ContainsRune("0123456789*#ABCD", key) {
					select {
					case keys <- key:
					default:
					}
				}
				return nil
			})
			return []diago.AudioReaderOption{diago.WithAudioReaderDTMF(dtmf)}
		}
	}
	return nil
}
func (l *Line) sendKeys(ctx context.Context, keys <-chan rune) {
	for {
		select {
		case <-ctx.Done():
			return
		case key, ok := <-keys:
			if !ok || ctx.Err() != nil {
				return
			}
			if !strings.ContainsRune("0123456789*#ABCD", key) {
				continue
			}
			c, e := current()
			if e == nil && ctx.Err() == nil && l.owns(c) && c.state == "0" {
				at("AT+VTS=" + string(key))
				if !pause(ctx, 120*time.Millisecond) {
					return
				}
			}
		}
	}
}
