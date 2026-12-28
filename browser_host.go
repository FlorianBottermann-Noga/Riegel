package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const browserErweiterungID = "hogpdpppnnlehpjcflbihopbjdhdnghj"
const browserHostName = "de.slowautomatics.infrastructure"

func browserKonfigPfad() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "sainfra", "browser-agent.json"), nil
}

func pruefeBrowserKonfig(k BrowserKonfig) error {
	u, err := url.Parse(k.URL)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return errors.New("Ungültige Adresse der Zentrale.")
	}
	ip := net.ParseIP(u.Hostname())
	if u.Scheme != "https" && !(u.Scheme == "http" && ip != nil && ip.IsLoopback()) {
		return errors.New("Browserkopplung benötigt HTTPS; HTTP ist nur an einer numerischen Loopbackadresse zulässig.")
	}
	if k.ID == "" || len(k.ID) > 100 || len(k.Token) < 32 || len(k.Token) > 100 || k.Zentrale == "" {
		return errors.New("Unvollständige Browserkopplung.")
	}
	return nil
}

func browserDateiSchreiben(pfad string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(pfad), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(pfad), ".sainfra-browser-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0o600); err == nil {
		_, err = f.Write(b)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), pfad)
}

func browserInstallieren(args []string) error {
	fs := flag.NewFlagSet("browser-installieren", flag.ContinueOnError)
	pfad := fs.String("konfig", "", "Von der Zentrale heruntergeladene Kopplungsdatei")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *pfad == "" {
		return errors.New("--konfig fehlt.")
	}
	b, err := os.ReadFile(*pfad)
	if err != nil {
		return err
	}
	var k BrowserKonfig
	if err = json.Unmarshal(b, &k); err != nil {
		return err
	}
	if err = pruefeBrowserKonfig(k); err != nil {
		return err
	}
	ziel, err := browserKonfigPfad()
	if err != nil {
		return err
	}
	if alt, err := os.ReadFile(ziel); err == nil {
		var vorher BrowserKonfig
		if json.Unmarshal(alt, &vorher) != nil || vorher.ID != k.ID || vorher.Zentrale != k.Zentrale || vorher.URL != k.URL || vorher.Token != k.Token {
			return errors.New("Eine andere Kopplung ist vorhanden. Vor einem bewussten Wechsel browser-agent.json und den zugehörigen Cache im Benutzerordner von Riegel entfernen.")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.Abs(exe)
	if err != nil {
		return err
	}
	manifest, err := json.MarshalIndent(map[string]any{
		"name": browserHostName, "description": "Riegel: signierte URL-Regeln", "path": exe, "type": "stdio",
		"allowed_origins": []string{"chrome-extension://" + browserErweiterungID + "/"},
	}, "", "  ")
	if err != nil {
		return err
	}
	if err = browserDateiSchreiben(ziel, b); err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	var ordner []string
	switch runtime.GOOS {
	case "windows":
		m := filepath.Join(filepath.Dir(ziel), browserHostName+".json")
		if err = browserDateiSchreiben(m, manifest); err != nil {
			return err
		}
		for _, hersteller := range []string{"Software\\Google\\Chrome", "Software\\Microsoft\\Edge"} {
			out, err := exec.Command("reg", "add", "HKCU\\"+hersteller+"\\NativeMessagingHosts\\"+browserHostName, "/ve", "/t", "REG_SZ", "/d", m, "/f").CombinedOutput()
			if err != nil {
				return fmt.Errorf("Browserregistrierung fehlgeschlagen: %v (%s)", err, out)
			}
		}
	case "darwin":
		for _, name := range []string{"Google/Chrome", "Chromium", "Google/ChromeForTesting", "Microsoft Edge"} {
			ordner = append(ordner, filepath.Join(home, "Library", "Application Support", name, "NativeMessagingHosts"))
		}
	default:
		for _, name := range []string{"google-chrome", "chromium", "google-chrome-for-testing", "microsoft-edge"} {
			ordner = append(ordner, filepath.Join(home, ".config", name, "NativeMessagingHosts"))
		}
	}
	for _, dir := range ordner {
		if err = browserDateiSchreiben(filepath.Join(dir, browserHostName+".json"), manifest); err != nil {
			return err
		}
	}
	fmt.Println("Browserkopplung installiert. Programmdatei sainfra an diesem Ort belassen. Erweiterung gemäß docs/browser.md laden; die Kopplungsdatei aus Downloads anschließend löschen.")
	return nil
}

type browserNachricht struct {
	Aktion string         `json:"aktion"`
	Status *BrowserStatus `json:"status,omitempty"`
}

type browserAntwort struct {
	Policy   *SigniertePolicy `json:"policy,omitempty"`
	GeraetID string           `json:"geraet_id,omitempty"`
	Veraltet bool             `json:"veraltet,omitempty"`
	OK       bool             `json:"ok,omitempty"`
	Fehler   string           `json:"fehler,omitempty"`
}

func liesBrowserNachricht(r io.Reader) (browserNachricht, error) {
	var in browserNachricht
	var groesse uint32
	if err := binary.Read(r, binary.LittleEndian, &groesse); err != nil {
		return in, err
	}
	if groesse == 0 || groesse > 16<<10 {
		return in, errors.New("Ungültige Native-Messaging-Nachrichtengröße.")
	}
	b := make([]byte, groesse)
	if _, err := io.ReadFull(r, b); err != nil {
		return in, err
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&in); err != nil {
		return in, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return in, errors.New("Mehrdeutige Browsernachricht.")
	}
	return in, nil
}

func schreibeBrowserAntwort(w io.Writer, out browserAntwort) error {
	b, err := json.Marshal(out)
	if err != nil {
		return err
	}
	if len(b) > (1<<20)-4 {
		return errors.New("Policy überschreitet Native-Messaging-Grenze.")
	}
	if err = binary.Write(w, binary.LittleEndian, uint32(len(b))); err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}

func browserAnfrage(k BrowserKonfig, pfad string, body any, out any) error {
	var b []byte
	var err error
	method := http.MethodGet
	if body != nil {
		b, err = json.Marshal(body)
		if err != nil {
			return err
		}
		method = http.MethodPost
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(k.URL, "/")+pfad, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+k.Token)
	req.Header.Set("X-SAInfra", "1")
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return errors.New("Weiterleitungen sind für die gekoppelte Zentrale gesperrt.")
	}}
	res, err := client.Do(req)
	if err != nil {
		return errors.New("Zentrale nicht erreichbar oder HTTPS-Zertifikat nicht vertrauenswürdig.")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("Zentrale antwortet mit HTTP %d.", res.StatusCode)
	}
	grenze := int64(1 << 20)
	if strings.Contains(pfad, "/agent/") {
		grenze = 48 << 20
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, grenze))
	if err != nil || int64(len(data)) >= grenze {
		return errors.New("Ungültige Antwortgröße.")
	}
	return json.Unmarshal(data, out)
}

func browserPolicyPruefen(e SigniertePolicy, k BrowserKonfig, stand uint64) (PolicyV2, error) {
	p, err := PruefePolicy(e, k.Zentrale, stand)
	if err != nil {
		return p, err
	}
	if p.GeraetID != k.ID || len(p.Regeln) > 500 {
		return p, errors.New("Falsches Gerät oder überschrittenes URL-Kontingent.")
	}
	for _, r := range p.Regeln {
		z, err := NormalisiereZiel(r.Ziel())
		if err != nil || z.Typ != "url" || z.Wert != r.Wert || len(z.Wert) > 1500 {
			return p, errors.New("Nicht unterstützte Browserregel.")
		}
		for _, x := range r.Ausnahmen {
			if x.Typ != "domain" || !x.Subdomains {
				return p, errors.New("Nicht unterstützte Browserausnahme.")
			}
		}
	}
	return p, nil
}

func browserHost(origin string, in io.Reader, out io.Writer) error {
	if origin != "chrome-extension://"+browserErweiterungID+"/" {
		return errors.New("Nicht zugelassene Browsererweiterung.")
	}
	pfad, err := browserKonfigPfad()
	if err != nil {
		return err
	}
	b, err := os.ReadFile(pfad)
	if err != nil {
		return err
	}
	var k BrowserKonfig
	if err := json.Unmarshal(b, &k); err != nil {
		return err
	}
	if err := pruefeBrowserKonfig(k); err != nil {
		return err
	}
	var cache SigniertePolicy
	var stand uint64
	if b, err := os.ReadFile(pfad + ".cache"); err == nil {
		if err := json.Unmarshal(b, &cache); err != nil {
			return errors.New("Browsercache beschädigt; bisherige Browserregeln bleiben unverändert.")
		}
		p, err := browserPolicyPruefen(cache, k, 0)
		if err != nil {
			return err
		}
		stand = p.Stand
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for {
		msg, err := liesBrowserNachricht(in)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		answer := browserAntwort{GeraetID: k.ID}
		switch msg.Aktion {
		case "policy":
			var e SigniertePolicy
			err = browserAnfrage(k, "/api/v2/browser/policy", nil, &e)
			if err == nil {
				var p PolicyV2
				p, err = browserPolicyPruefen(e, k, stand)
				if err == nil {
					var data []byte
					data, err = json.Marshal(e)
					if err == nil {
						err = browserDateiSchreiben(pfad+".cache", data)
					}
					if err == nil {
						cache, stand = e, p.Stand
					}
				}
			}
			if err != nil {
				answer.Fehler, answer.Veraltet = err.Error(), true
			}
			if cache.Inhalt != "" {
				answer.Policy = &cache
			}
		case "status":
			if msg.Status == nil {
				err = errors.New("Status fehlt.")
			} else {
				err = browserAnfrage(k, "/api/v2/browser/status", msg.Status, &map[string]any{})
				answer.OK = err == nil
			}
		default:
			err = errors.New("Unbekannte Browseraktion.")
		}
		if err != nil && answer.Fehler == "" {
			answer.Fehler = err.Error()
		}
		if err := schreibeBrowserAntwort(out, answer); err != nil {
			return err
		}
	}
}
