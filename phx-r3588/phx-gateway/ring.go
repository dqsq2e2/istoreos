package main

import (
	"context"
	"errors"
	"github.com/emiago/diago"
	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"
	"net"
	"strconv"
	"time"
)

type picked struct {
	id, addr, peer string
	d              *diago.DialogClientSession
	m              *diago.DialogMedia
	declined       bool
}

func (p picked) close() {
	if p.d != nil {
		hangup(p.d)
		p.d.Close()
	}
}
func fork(ctx context.Context, dg *diago.Diago, r *registrar, target, caller string, endOnReject bool) picked {
	group, stop := context.WithCancel(ctx)
	defer stop()
	type leg struct {
		addr   string
		cancel context.CancelFunc
	}
	started := map[string]leg{}
	declined := map[string]bool{}
	results := make(chan picked)
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		contacts := r.snapshot()
		for id, l := range started {
			if contacts[id] != l.addr {
				l.cancel()
				delete(started, id)
			}
		}
		for id, addr := range contacts {
			if target != "all" && target != id || declined[id] || started[id].addr == addr {
				continue
			}
			host, p, e := net.SplitHostPort(addr)
			if e != nil {
				continue
			}
			port, _ := strconv.Atoi(p)
			ring, cancel := context.WithCancel(group)
			started[id] = leg{addr, cancel}
			go func() {
				user := caller
				if !phone.MatchString(user) && !extID.MatchString(user) {
					user = "anonymous"
				}
				from := &sip.FromHeader{DisplayName: user, Address: sip.Uri{User: user, Host: r.endpoint.IP, Port: 5062}, Params: sip.NewParams()}
				d, m, e := dg.Invite(ring, sip.Uri{User: id, Host: sipHost(host), Port: port}, diago.InviteOptions{Headers: []sip.Header{from}})
				var failure *sipgo.ErrDialogResponse
				deny := errors.As(e, &failure) && (failure.Res.StatusCode == 603 || failure.Res.StatusCode == 486)
				result := picked{id, addr, host, d, m, deny}
				select {
				case results <- result:
				case <-group.Done():
					result.close()
				}
			}()
		}
		select {
		case <-group.Done():
			return picked{}
		case <-tick.C:
		case got := <-results:
			if r.snapshot()[got.id] != got.addr || group.Err() != nil {
				go got.close()
				continue
			}
			if got.d != nil {
				return got
			}
			if got.declined {
				declined[got.id] = true
				if endOnReject {
					return got
				}
			}
		}
	}
}
func watchLocal(ctx context.Context, dg *diago.Diago, s SIP, r *registrar) {
	last := ""
	for pause(ctx, time.Second) {
		if active.Load() || simPresence(simState.Load()) == simAbsent {
			continue
		}
		c, e := current()
		if e != nil {
			continue
		}
		if c.id == "" {
			last = ""
			continue
		}
		if c.dir != "1" || c.state != "4" || last == c.id+c.number {
			continue
		}
		target := s.pick(c.number)
		if target == "off" {
			last = c.id + c.number
			rec := newCall("来电", "", c.number)
			rec.filtered = true
			rec.Result = "规则不转接"
			rec.finish()
			continue
		}
		if !reserve() {
			continue
		}
		last = c.id + c.number
		func() {
			defer active.Store(false)
			rec := newCall("来电", "", c.number)
			defer rec.finish()
			rec.Result = "未接来电"
			lineStatus.Store("分机振铃中")
			defer lineStatus.Store("空闲")
			ring, cancel := context.WithTimeout(ctx, time.Duration(s.Timeout)*time.Second)
			defer cancel()
			event := &rec.notification
			event.target = target
			if target != "all" {
				event.to, event.extension = target, target
			}
			rec.ringing(ring)
			go func() {
				for pause(ring, 700*time.Millisecond) {
					if next, e := current(); e == nil && next != c {
						cancel()
						return
					}
				}
			}()
			winner := fork(ring, dg, r, target, c.number, s.Reject == "end")
			cancel()
			rec.Extension = winner.id
			if winner.declined {
				rec.Result = "已拒接"
				if next, e := current(); e == nil && next == c {
					at("AT+CHUP")
				}
				return
			}
			if winner.d == nil {
				return
			}
			defer winner.close()
			call, end := context.WithTimeout(ctx, time.Hour)
			defer end()
			stop := context.AfterFunc(winner.d.Context(), end)
			defer stop()
			l, e := openLine(call, c.id, c.number, 0, nil)
			if e != nil {
				rec.Result = e.Error()
				return
			}
			rec.connected()
			defer l.close()
			l.bridge(call, winner.m, winner.peer, rec)
		}()
	}
}
