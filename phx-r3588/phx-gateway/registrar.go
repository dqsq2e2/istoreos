package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"github.com/emiago/sipgo/sip"
	"github.com/icholy/digest"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Extension struct {
	ID, Name, Password string
	Enabled, Outbound  bool
}
type Rule struct{ Pattern, Target string }
type Endpoint struct{ Key, Network, Device, IP, Subnet string }
type binding struct {
	Addr  string
	Until time.Time
}
type challenge struct {
	source  string
	expires time.Time
}
type registrar struct {
	mu       sync.Mutex
	endpoint Endpoint
	users    map[string]Extension
	contacts map[string]binding
	nonces   map[string]challenge
}

var server atomic.Pointer[registrar]
var extID = regexp.MustCompile(`^[0-9]{2,10}$`)
var pattern = regexp.MustCompile(`^\+?[0-9]{1,15}\*?$`)

func (s SIP) endpoint() (Endpoint, error) {
	for _, v := range endpoints() {
		if v.Key == s.Gateway && v.IP != "" {
			if s.Mode == "local" && s.Trusted != "" {
				_, n, e := net.ParseCIDR(s.Trusted)
				if e != nil || (n.IP.To4() == nil) != (net.ParseIP(v.IP).To4() == nil) {
					return Endpoint{}, errors.New("请填写与网关同一地址族的访问信任网段")
				}
				bits, _ := n.Mask.Size()
				if bits == 0 {
					return Endpoint{}, errors.New("请限定客户端来源网段")
				}
				v.Subnet = n.String()
			}
			return v, nil
		}
	}
	return Endpoint{}, errors.New("所选接口没有可用地址，请切换网关")
}
func (s SIP) routeCheck() error {
	ids := map[string]bool{}
	for _, x := range s.Users {
		if !extID.MatchString(x.ID) || ids[x.ID] {
			return errors.New("分机号须为 2 至 10 位数字，不能重复")
		}
		ids[x.ID] = true
	}
	switch s.Route {
	case "all", "off":
	case "one":
		if !ids[s.Target] {
			return errors.New("请选择存在的分机")
		}
	case "rules":
		if len(s.Rules) == 0 || len(s.Rules) > 40 {
			return errors.New("请设置 1 至 40 条来电规则")
		}
		seen := map[string]bool{}
		for i, r := range s.Rules {
			if !pattern.MatchString(r.Pattern) && r.Pattern != "*" || seen[r.Pattern] || r.Pattern == "*" && i < len(s.Rules)-1 {
				return errors.New("请检查重复的号码规则，通配 * 只能放在最后")
			}
			seen[r.Pattern] = true
			if r.Target != "all" && r.Target != "off" && !ids[r.Target] {
				return errors.New("规则指向已删除的分机")
			}
		}
	default:
		return errors.New("请选择来电策略")
	}
	return nil
}
func (s SIP) pick(number string) string {
	switch s.Route {
	case "one":
		return s.Target
	case "all":
		return "all"
	case "rules":
		for _, r := range s.Rules {
			p := strings.TrimSuffix(r.Pattern, "*")
			if r.Pattern == "*" || strings.HasSuffix(r.Pattern, "*") && strings.HasPrefix(normalize(number), normalize(p)) || !strings.HasSuffix(r.Pattern, "*") && normalize(number) == normalize(p) {
				return r.Target
			}
		}
	}
	return "off"
}
func preview(s SIP, n string) (reply, error) {
	if !phone.MatchString(n) {
		return nil, errors.New("请输入完整来电号码")
	}
	if e := s.routeCheck(); e != nil {
		return nil, e
	}
	return reply{"target": s.pick(n)}, nil
}
func (s *SIP) prepare(old SIP) error {
	if s.Mode == "" {
		s.Mode = "local"
	}
	if s.Mode != "local" && s.Mode != "pbx" {
		return bad
	}
	s.Gateway = migrateGateway(s.Gateway)
	if s.Gateway == "" {
		s.Gateway = "lan:4"
	}
	if s.Route == "" {
		s.Route = "all"
	}
	if s.DialTimeout == 0 {
		s.DialTimeout = 45
	}
	if s.DialTimeout < 5 || s.DialTimeout > 90 {
		return errors.New("外呼等待时间为 5 至 90 秒")
	}
	if s.Timeout == 0 {
		s.Timeout = 38
	}
	if s.Reject == "" {
		s.Reject = "single"
	}
	if len(s.Users) > 16 || s.Timeout < 5 || s.Timeout > 90 || s.Reject != "single" && s.Reject != "end" {
		return errors.New("最多 16 个分机，振铃时间为 5 至 90 秒")
	}
	if e := s.validatePolicy(); e != nil {
		return e
	}
	count := 0
	for i, x := range s.Users {
		if x.Password == "" {
			for _, a := range old.Users {
				if x.ID == a.ID {
					x.Password = a.Password
				}
			}
		}
		if len(x.Name) > 80 || len(x.Password) < 10 || len(x.Password) > 96 || strings.ContainsAny(x.Password, "\r\n") {
			return errors.New("请为每个分机设置 10 至 96 字节的密码")
		}
		if x.Enabled {
			count++
		}
		s.Users[i] = x
	}
	if e := s.routeCheck(); e != nil {
		return e
	}
	if s.Mode == "local" && s.Enabled && count == 0 {
		return errors.New("请先添加并启用至少一个分机")
	}
	return nil
}
func newRegistrar(s SIP, ep Endpoint) *registrar {
	r := &registrar{endpoint: ep, users: map[string]Extension{}, contacts: map[string]binding{}, nonces: map[string]challenge{}}
	for _, x := range s.Users {
		if x.Enabled {
			r.users[x.ID] = x
		}
	}
	return r
}
func (r *registrar) snapshot() map[string]string {
	out := map[string]string{}
	if r == nil {
		return out
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, b := range r.contacts {
		if time.Now().Before(b.Until) {
			out[id] = b.Addr
		}
	}
	return out
}
func (r *registrar) permitted(addr string) bool {
	host, _, e := net.SplitHostPort(addr)
	_, n, err := net.ParseCIDR(r.endpoint.Subnet)
	return e == nil && err == nil && n.Contains(net.ParseIP(host))
}
func answer(req *sip.Request, tx sip.ServerTransaction, code int, text string, h ...sip.Header) {
	res := sip.NewResponseFromRequest(req, code, text, nil)
	for _, v := range h {
		res.AppendHeader(v)
	}
	tx.Respond(res)
}

const realm = "PHX-R3588"

func (r *registrar) auth(req *sip.Request, tx sip.ServerTransaction, user string) bool {
	src := req.Source()
	if !r.permitted(src) {
		answer(req, tx, 403, "Forbidden")
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if h := req.GetHeader("Authorization"); h != nil {
		a, e := digest.ParseCredentials(h.Value())
		if e == nil {
			c := r.nonces[a.Nonce]
			x, ok := r.users[user]
			if ok && a.Username == user && a.Realm == realm && a.URI == req.Recipient.String() && a.QOP == "auth" && a.Nc > 0 && a.Cnonce != "" && c.source == src && now.Before(c.expires) {
				expected, e := digest.Digest(&digest.Challenge{Realm: realm, Nonce: a.Nonce, Algorithm: "MD5", QOP: []string{"auth"}}, digest.Options{Username: user, Password: x.Password, URI: a.URI, Method: string(req.Method), Cnonce: a.Cnonce, Count: a.Nc})
				if e == nil && subtle.ConstantTimeCompare([]byte(expected.Response), []byte(a.Response)) == 1 {
					delete(r.nonces, a.Nonce)
					return true
				}
				answer(req, tx, 403, "Forbidden")
				return false
			}
		}
	}
	for k, c := range r.nonces {
		if now.After(c.expires) {
			delete(r.nonces, k)
		}
	}
	if len(r.nonces) >= 512 {
		answer(req, tx, 503, "Busy")
		return false
	}
	var b [24]byte
	rand.Read(b[:])
	nonce := hex.EncodeToString(b[:])
	r.nonces[nonce] = challenge{src, now.Add(45 * time.Second)}
	answer(req, tx, 401, "Unauthorized", sip.NewHeader("WWW-Authenticate", `Digest realm="`+realm+`", nonce="`+nonce+`", algorithm=MD5, qop="auth"`))
	return false
}
func (r *registrar) register(req *sip.Request, tx sip.ServerTransaction) {
	if req.To() == nil || req.From() == nil || req.To().Address.User != req.From().Address.User {
		answer(req, tx, 400, "Bad Request")
		return
	}
	id := req.To().Address.User
	if !r.auth(req, tx, id) {
		return
	}
	c := req.Contact()
	if c == nil {
		answer(req, tx, 200, "OK")
		return
	}
	seconds := "300"
	if h := req.GetHeader("Expires"); h != nil {
		seconds = h.Value()
	}
	if x, ok := c.Params.Get("expires"); ok {
		seconds = x
	}
	n, e := strconv.Atoi(seconds)
	if e != nil || n < 0 {
		answer(req, tx, 400, "Bad Expires")
		return
	}
	n = min(n, 600)
	r.mu.Lock()
	if n == 0 {
		if r.contacts[id].Addr == req.Source() {
			delete(r.contacts, id)
		}
	} else {
		r.contacts[id] = binding{req.Source(), time.Now().Add(time.Duration(n) * time.Second)}
	}
	r.mu.Unlock()
	contact := c.Clone()
	contact.Params.Add("expires", strconv.Itoa(n))
	exp := sip.ExpiresHeader(n)
	answer(req, tx, 200, "OK", contact, &exp)
}
