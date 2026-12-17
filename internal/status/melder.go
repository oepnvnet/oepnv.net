package status

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/http"
	"net/smtp"
	"strings"

	"github.com/oepnvnet/server/internal/einstellungen"
)

type Melder interface {
	Melde(ctx context.Context, titel, text string, dringend bool) error
}

type Mehrere []Melder

func (m Mehrere) Melde(ctx context.Context, titel, text string, dringend bool) error {
	var fehler []error
	for _, x := range m {
		if err := x.Melde(ctx, titel, text, dringend); err != nil {
			fehler = append(fehler, err)
		}
	}
	return errors.Join(fehler...)
}

type Ntfy struct {
	URL  string
	HTTP *http.Client
}

func (n Ntfy) Melde(ctx context.Context, titel, text string, dringend bool) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.URL, strings.NewReader(text))
	if err != nil {
		return fmt.Errorf("ntfy-Adresse %q ist ungültig: %w", n.URL, err)
	}
	req.Header.Set("Title", mime.QEncoding.Encode("utf-8", titel))
	prio := "default"
	if dringend {
		prio = "high"
	}
	req.Header.Set("Priority", prio)
	resp, err := n.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("ntfy %s ist nicht erreichbar: %w. Adresse und Netz prüfen.", n.URL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("ntfy %s lehnt die Nachricht ab (%d). Thema-Adresse und Zugriffsrechte prüfen.", n.URL, resp.StatusCode)
	}
	return nil
}

type Mail struct {
	Server, Absender, An, Benutzer, Passwort string
}

func (m Mail) Melde(_ context.Context, titel, text string, _ bool) error {
	host, _, err := net.SplitHostPort(m.Server)
	if err != nil {
		return fmt.Errorf("benachrichtigung.smtp_server %q braucht die Form host:port.", m.Server)
	}
	var auth smtp.Auth
	if m.Benutzer != "" {
		auth = smtp.PlainAuth("", m.Benutzer, m.Passwort, host)
	}
	nachricht := "From: " + m.Absender + "\r\nTo: " + m.An + "\r\nSubject: " + mime.QEncoding.Encode("utf-8", titel) +
		"\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n" + text + "\r\n"
	if err := smtp.SendMail(m.Server, auth, m.Absender, []string{m.An}, []byte(nachricht)); err != nil {
		return fmt.Errorf("Mail an %s über %s ließ sich nicht senden: %w. SMTP-Server, Zugang (SMTP_BENUTZER, SMTP_PASSWORT) und Absender prüfen.", m.An, m.Server, err)
	}
	return nil
}

// BaueMelder erzeugt aus benachrichtigung.ziele die Melder. Zugangsdaten für SMTP kommen aus der Umgebung.
func BaueMelder(e einstellungen.Benachrichtigung, getenv func(string) string, client *http.Client) (Melder, error) {
	var m Mehrere
	for _, ziel := range e.Ziele {
		art, wert, _ := strings.Cut(ziel, ":")
		switch art {
		case "ntfy":
			m = append(m, Ntfy{URL: wert, HTTP: client})
		case "mail":
			m = append(m, Mail{Server: e.SMTPServer, Absender: e.SMTPAbsender, An: wert, Benutzer: getenv("SMTP_BENUTZER"), Passwort: getenv("SMTP_PASSWORT")})
		default:
			return nil, fmt.Errorf("benachrichtigung.ziele: %q ist unbekannt. Erlaubt sind ntfy:<Thema-URL> und mail:<Adresse>.", ziel)
		}
	}
	return m, nil
}
