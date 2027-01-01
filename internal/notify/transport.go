package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Log is the Notifier of a server with no push service set up. It writes each
// message to the log, so that alerts are not lost without a trace.
type Log struct{ Logger *slog.Logger }

func (l Log) Send(_ context.Context, m Message) error {
	l.Logger.Info("push (no transport configured)", "priority", string(m.Priority), "title", m.Title, "body", m.Body)
	return nil
}

// Ntfy delivers through an ntfy server: the owner's own, or a hosted one. The
// phone subscribes to the topic in the ntfy app.
type Ntfy struct {
	// Server is the ntfy server's address, and Topic the topic to publish
	// to. ParseNtfy splits a topic URL into the two.
	Server string
	Topic  string
	// Token is an access token for a server that wants one. Empty sends
	// none.
	Token  string
	Client *http.Client
}

// ParseNtfy reads a topic URL such as "https://ntfy.example.net/cashbacks".
func ParseNtfy(topicURL, token string) (*Ntfy, error) {
	u, err := url.Parse(topicURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("notify: %q is not an http or https address", topicURL)
	}
	topic := strings.Trim(u.Path, "/")
	if topic == "" || strings.Contains(topic, "/") {
		return nil, fmt.Errorf("notify: %q must end in one topic name", topicURL)
	}
	return &Ntfy{
		Server: u.Scheme + "://" + u.Host,
		Topic:  topic,
		Token:  token,
		Client: &http.Client{Timeout: 15 * time.Second},
	}, nil
}

// Send publishes one message as JSON, which carries any character in the
// title.
func (n *Ntfy) Send(ctx context.Context, m Message) error {
	priority := 3
	if m.Priority == PriorityAlert {
		priority = 4
	}
	doc, err := json.Marshal(map[string]any{
		"topic":    n.Topic,
		"title":    m.Title,
		"message":  m.Body,
		"priority": priority,
		"click":    m.Link,
		"tags":     []string{"credit_card"},
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.Server, bytes.NewReader(doc))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if n.Token != "" {
		req.Header.Set("Authorization", "Bearer "+n.Token)
	}
	client := n.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("notify: ntfy: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("notify: ntfy answered %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	return nil
}
