// Package fakead è un finto Active Directory in memoria per i test end-to-end
// (e2e/, cmd/fakead): bind semplice con password, ricerca con i filtri di
// internal/ldapserver e la regola LDAP_MATCHING_RULE_IN_CHAIN
// (memberOf:1.2.840.113556.1.4.1941:=<gruppo>, annidati compresi) usata dal
// sync per le regole `adgroup`. Mai in produzione: le password della
// directory sono in chiaro nel file di fixture.
package fakead

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"

	"github.com/Comune-di-Montesilvano/Rubrica/internal/ldapserver"
	"github.com/go-ldap/ldap/v3"
	"github.com/hashicorp/go-hclog"
	"github.com/jimlambrt/gldap"
)

// InChainRule è l'OID di LDAP_MATCHING_RULE_IN_CHAIN.
const InChainRule = "1.2.840.113556.1.4.1941"

// Directory è il contenuto del finto AD (file JSON di fixture).
type Directory struct {
	BaseDN string `json:"baseDN"`
	// Account di servizio del sync (LDAP_BIND_DN / LDAP_BIND_PASSWORD).
	Service Account `json:"service"`
	Users   []User  `json:"users"`
	Groups  []Group `json:"groups"`
}

type Account struct {
	DN       string `json:"dn"`
	Password string `json:"password"`
}

// User: Attrs come in AD (sAMAccountName, userPrincipalName, mail, ...).
// memberOf è calcolato dai Members dei gruppi, non va scritto qui.
type User struct {
	DN       string              `json:"dn"`
	Password string              `json:"password"`
	Attrs    map[string][]string `json:"attrs"`
}

// Group: Members sono DN di utenti o di altri gruppi (annidamento).
type Group struct {
	DN      string   `json:"dn"`
	Members []string `json:"members"`
}

// Load legge e valida una directory da file.
func Load(path string) (*Directory, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var d Directory
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if d.BaseDN == "" || d.Service.DN == "" || d.Service.Password == "" {
		return nil, fmt.Errorf("%s: baseDN e service (dn, password) obbligatori", path)
	}
	return &d, nil
}

// Server è il finto AD. Le entry sono costruite una volta (directory statica).
type Server struct {
	dir     *Directory
	entries []*ldapserver.Entry
	parents map[string][]string // DN (minuscolo) → gruppi di cui è membro diretto
	gs      *gldap.Server

	mu     sync.Mutex
	authed map[int]bool
}

func key(dn string) string {
	if p, err := ldap.ParseDN(dn); err == nil {
		return strings.ToLower(p.String())
	}
	return strings.ToLower(dn)
}

// New costruisce il server dalla directory.
func New(d *Directory) (*Server, error) {
	s := &Server{dir: d, parents: map[string][]string{}, authed: map[int]bool{}}
	for _, g := range d.Groups {
		for _, m := range g.Members {
			s.parents[key(m)] = append(s.parents[key(m)], g.DN)
		}
	}
	for _, u := range d.Users {
		attrs := map[string][]string{}
		for k, v := range u.Attrs {
			attrs[k] = v
		}
		attrs["distinguishedName"] = []string{u.DN}
		if direct := s.parents[key(u.DN)]; len(direct) > 0 {
			attrs["memberOf"] = direct
		}
		s.entries = append(s.entries, &ldapserver.Entry{DN: u.DN, Attrs: attrs})
	}
	for _, g := range d.Groups {
		attrs := map[string][]string{"objectClass": {"top", "group"}, "distinguishedName": {g.DN}, "member": g.Members}
		if p, err := ldap.ParseDN(g.DN); err == nil && len(p.RDNs) > 0 {
			attrs["cn"] = []string{p.RDNs[0].Attributes[0].Value}
		}
		if direct := s.parents[key(g.DN)]; len(direct) > 0 {
			attrs["memberOf"] = direct
		}
		s.entries = append(s.entries, &ldapserver.Entry{DN: g.DN, Attrs: attrs})
	}
	// La base deve esistere come entry (altrimenti noSuchObject).
	s.entries = append(s.entries, &ldapserver.Entry{DN: d.BaseDN, Attrs: map[string][]string{"objectClass": {"top", "domain"}}})

	gs, err := gldap.NewServer(
		gldap.WithLogger(hclog.New(&hclog.LoggerOptions{Name: "fakead", Level: hclog.Warn})),
		gldap.WithOnClose(func(id int) { s.setAuthed(id, false) }),
	)
	if err != nil {
		return nil, err
	}
	mux, err := gldap.NewMux()
	if err != nil {
		return nil, err
	}
	if err := mux.Bind(s.handleBind); err != nil {
		return nil, err
	}
	if err := mux.Search(s.handleSearch); err != nil {
		return nil, err
	}
	if err := gs.Router(mux); err != nil {
		return nil, err
	}
	s.gs = gs
	return s, nil
}

// Run ascolta su addr finché Stop.
func (s *Server) Run(addr string) error { return s.gs.Run(addr) }
func (s *Server) Stop() error           { return s.gs.Stop() }
func (s *Server) Ready() bool           { return s.gs.Ready() }

func (s *Server) setAuthed(id int, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ok {
		s.authed[id] = true
	} else {
		delete(s.authed, id)
	}
}

func (s *Server) isAuthed(id int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.authed[id]
}

// Authenticate: come AD, il nome di bind può essere il DN, il
// userPrincipalName o DOMINIO\sAMAccountName. Password vuota = rifiuto (AD
// la tratterebbe come bind anonimo non autenticato).
func (s *Server) Authenticate(name, password string) bool {
	if password == "" {
		return false
	}
	if key(name) == key(s.dir.Service.DN) {
		return eq(password, s.dir.Service.Password)
	}
	for _, u := range s.dir.Users {
		if u.Password != "" && s.names(u, name) {
			return eq(password, u.Password)
		}
	}
	return false
}

func (s *Server) names(u User, name string) bool {
	if key(name) == key(u.DN) {
		return true
	}
	for _, upn := range attr(u, "userPrincipalName") {
		if strings.EqualFold(upn, name) {
			return true
		}
	}
	if i := strings.LastIndex(name, `\`); i >= 0 {
		for _, sam := range attr(u, "sAMAccountName") {
			if strings.EqualFold(sam, name[i+1:]) {
				return true
			}
		}
	}
	return false
}

func attr(u User, name string) []string {
	for k, v := range u.Attrs {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return nil
}

func eq(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// InChain: true se dn è membro di group, direttamente o tramite gruppi annidati.
func (s *Server) InChain(dn, group string) bool {
	want := key(group)
	seen := map[string]bool{}
	queue := []string{key(dn)}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, p := range s.parents[cur] {
			k := key(p)
			if k == want {
				return true
			}
			if !seen[k] {
				seen[k] = true
				queue = append(queue, k)
			}
		}
	}
	return false
}

func (s *Server) extensible(e *ldapserver.Entry, attr, rule, value string) bool {
	if rule == InChainRule && strings.EqualFold(attr, "memberOf") {
		return s.InChain(e.DN, value)
	}
	return false
}

func (s *Server) handleBind(w *gldap.ResponseWriter, r *gldap.Request) {
	resp := r.NewBindResponse(gldap.WithResponseCode(gldap.ResultInvalidCredentials))
	defer func() { _ = w.Write(resp) }()
	m, err := r.GetSimpleBindMessage()
	if err != nil {
		s.setAuthed(r.ConnectionID(), false)
		return
	}
	ok := s.Authenticate(m.UserName, string(m.Password))
	s.setAuthed(r.ConnectionID(), ok)
	if !ok {
		log.Printf("[FAKEAD] bind rifiutato: %q", m.UserName)
		return
	}
	resp.SetResultCode(gldap.ResultSuccess)
}

func (s *Server) handleSearch(w *gldap.ResponseWriter, r *gldap.Request) {
	resp := r.NewSearchDoneResponse(gldap.WithResponseCode(gldap.ResultSuccess))
	defer func() { _ = w.Write(resp) }()
	// Come AD (000004DC): niente ricerche senza bind.
	if !s.isAuthed(r.ConnectionID()) {
		resp.SetResultCode(gldap.ResultOperationsError)
		return
	}
	m, err := r.GetSearchMessage()
	if err != nil {
		resp.SetResultCode(gldap.ResultProtocolError)
		return
	}
	f, err := ldapserver.ParseFilterExt(m.Filter, s.extensible)
	if err != nil {
		resp.SetResultCode(gldap.ResultProtocolError)
		return
	}
	matched, found := ldapserver.SelectEntries(s.entries, m.BaseDN, m.Scope, f)
	if !found {
		resp.SetResultCode(gldap.ResultNoSuchObject)
		return
	}
	if m.SizeLimit > 0 && int64(len(matched)) > m.SizeLimit {
		matched = matched[:m.SizeLimit]
		resp.SetResultCode(gldap.ResultSizeLimitExceeded)
	}
	for _, e := range matched {
		_ = w.Write(r.NewSearchResponseEntry(e.DN, gldap.WithAttributes(ldapserver.SelectAttributes(e, m.Attributes))))
	}
}
