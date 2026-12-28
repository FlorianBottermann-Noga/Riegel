package main

import "strings"

// passtMuster: * steht für beliebige Zeichen; das Muster gilt auch für Subdomains der Treffer.
func passtMuster(muster, name string) bool {
	for {
		if globPasst(muster, name) {
			return true
		}
		i := strings.IndexByte(name, '.')
		if i < 0 {
			return false
		}
		name = name[i+1:]
	}
}

func globPasst(muster, s string) bool {
	if !strings.Contains(muster, "*") {
		return muster == s
	}
	teile := strings.Split(muster, "*")
	if !strings.HasPrefix(s, teile[0]) {
		return false
	}
	s = s[len(teile[0]):]
	letzter := teile[len(teile)-1]
	for _, t := range teile[1 : len(teile)-1] {
		i := strings.Index(s, t)
		if i < 0 {
			return false
		}
		s = s[i+len(t):]
	}
	return strings.HasSuffix(s, letzter)
}

// Sperrliste prüft Namen inklusive aller Subdomains: "tiktok.com" sperrt auch "m.tiktok.com".
// Muster mit * werden zusätzlich geprüft.
type Sperrliste struct {
	m      map[string]struct{}
	muster []string
}

func NeueSperrliste(eintraege []string) *Sperrliste {
	l := &Sperrliste{m: make(map[string]struct{}, len(eintraege))}
	for _, d := range eintraege {
		d = strings.ToLower(strings.TrimSuffix(d, "."))
		if strings.Contains(d, "*") {
			l.muster = append(l.muster, d)
		} else {
			l.m[d] = struct{}{}
		}
	}
	return l
}

// Enthaelt liefert true, wenn name, eine übergeordnete Domain oder ein Muster passt.
func (l *Sperrliste) Enthaelt(name string) bool {
	if l == nil {
		return false
	}
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	for _, m := range l.muster {
		if passtMuster(m, name) {
			return true
		}
	}
	if len(l.m) == 0 {
		return false
	}
	for {
		if _, ok := l.m[name]; ok {
			return true
		}
		i := strings.IndexByte(name, '.')
		if i < 0 {
			return false
		}
		name = name[i+1:]
	}
}
