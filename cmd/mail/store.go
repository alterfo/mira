package main

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/encoding/ianaindex"
)

var (
	errMessageTooLarge = errors.New("message too large")
	errMailboxFull     = errors.New("mailbox full")
	errMessageNotFound = errors.New("message not found")
	messageIDPattern   = regexp.MustCompile(`^[0-9]{1,20}-[0-9a-f]{16}\.eml$`)
	wordDecoder        = mime.WordDecoder{CharsetReader: charsetReader}
)

type Store struct {
	Dir        string
	MaxBytes   int64
	QuotaBytes int64
	saveMu     sync.Mutex
}

type MessageMeta struct {
	ID      string    `json:"id"`
	From    string    `json:"from"`
	Subject string    `json:"subject"`
	Date    time.Time `json:"date"`
	Size    int64     `json:"size"`
	Snippet string    `json:"snippet"`
}

type MessageDetail struct {
	MessageMeta
	To        string `json:"to"`
	Text      string `json:"text"`
	Raw       string `json:"raw"`
	Truncated bool   `json:"truncated"`
}

func NewStore(dir string, maxBytes int64) *Store {
	return &Store{Dir: dir, MaxBytes: maxBytes}
}

func (s *Store) inboxDir() string {
	return filepath.Join(s.Dir, "inbox")
}

func (s *Store) Init() error {
	return os.MkdirAll(s.inboxDir(), 0o700)
}

func (s *Store) Ready() error {
	info, err := os.Stat(s.inboxDir())
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("mailbox path is not a directory")
	}
	return nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func charsetReader(label string, r io.Reader) (io.Reader, error) {
	enc, err := ianaindex.MIME.Encoding(strings.TrimSpace(label))
	if err != nil || enc == nil {
		return r, nil
	}
	return enc.NewDecoder().Reader(r), nil
}

func decodeCharset(data []byte, label string) string {
	enc, err := ianaindex.MIME.Encoding(strings.TrimSpace(label))
	if err != nil || enc == nil {
		return string(data)
	}
	decoded, err := enc.NewDecoder().Bytes(data)
	if err != nil {
		return string(data)
	}
	return string(decoded)
}

func headerSafe(value string) string {
	return strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == 0 {
			return -1
		}
		return r
	}, value)
}

func (s *Store) Save(raw []byte, envelopeFrom string, envelopeTo []string, remote, helo, domain string, tlsUsed bool) (string, error) {
	received := "with ESMTP"
	if tlsUsed {
		received = "with ESMTPS"
	}
	trace := fmt.Sprintf("from %s ([%s]) by %s %s",
		headerSafe(helo), headerSafe(remote), headerSafe(domain), received)
	return s.save(raw, envelopeFrom, envelopeTo, trace)
}

func (s *Store) SaveCloudflare(raw []byte, envelopeFrom string, envelopeTo []string) (string, error) {
	return s.save(raw, envelopeFrom, envelopeTo,
		"from cloudflare-email-routing by mail.alterfo.ru with HTTPS")
}

func (s *Store) save(raw []byte, envelopeFrom string, envelopeTo []string, received string) (string, error) {
	if int64(len(raw)) > s.MaxBytes {
		return "", errMessageTooLarge
	}
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	if s.QuotaBytes > 0 {
		entries, err := os.ReadDir(s.inboxDir())
		if err != nil {
			return "", err
		}
		var used int64
		for _, e := range entries {
			if info, err := e.Info(); err == nil && !e.IsDir() {
				used += info.Size()
			}
		}
		if used+int64(len(raw))+512 > s.QuotaBytes {
			return "", errMailboxFull
		}
	}
	now := time.Now().UTC()
	id := fmt.Sprintf("%d-%s.eml", now.UnixNano(), randomHex(8))
	var b bytes.Buffer
	fmt.Fprintf(&b, "Received: %s id %s; %s\r\n", received, id, now.Format(time.RFC1123Z))
	fmt.Fprintf(&b, "X-Mira-Envelope-From: <%s>\r\n", headerSafe(envelopeFrom))
	for _, to := range envelopeTo {
		fmt.Fprintf(&b, "X-Mira-Envelope-To: <%s>\r\n", headerSafe(to))
	}
	fmt.Fprintf(&b, "X-Mira-Received-At: %s\r\n", now.Format(time.RFC3339))
	b.Write(raw)
	if !bytes.HasSuffix(raw, []byte("\r\n")) {
		b.WriteString("\r\n")
	}

	tmp := filepath.Join(s.inboxDir(), ".tmp-"+id)
	final := filepath.Join(s.inboxDir(), id)
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	if _, err = f.Write(b.Bytes()); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if dir, err := os.Open(s.inboxDir()); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return id, nil
}

func (s *Store) path(id string) (string, error) {
	if !messageIDPattern.MatchString(id) {
		return "", errMessageNotFound
	}
	return filepath.Join(s.inboxDir(), id), nil
}

func (s *Store) List() ([]MessageMeta, error) {
	entries, err := os.ReadDir(s.inboxDir())
	if err != nil {
		if os.IsNotExist(err) {
			return []MessageMeta{}, nil
		}
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		if !e.IsDir() && messageIDPattern.MatchString(e.Name()) {
			ids = append(ids, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	out := make([]MessageMeta, 0, len(ids))
	for _, id := range ids {
		meta, err := s.meta(id)
		if err != nil {
			continue
		}
		out = append(out, meta)
	}
	return out, nil
}

func decodeHeader(value string) string {
	value = strings.ReplaceAll(value, "\r\n", " ")
	if decoded, err := wordDecoder.DecodeHeader(value); err == nil {
		return decoded
	}
	return value
}

func (s *Store) meta(id string) (MessageMeta, error) {
	p, err := s.path(id)
	if err != nil {
		return MessageMeta{}, err
	}
	stat, err := os.Stat(p)
	if err != nil {
		return MessageMeta{}, err
	}
	f, err := os.Open(p)
	if err != nil {
		return MessageMeta{}, err
	}
	defer f.Close()

	msg, err := mail.ReadMessage(bufio.NewReader(f))
	if err != nil {
		return MessageMeta{}, err
	}
	date, err := msg.Header.Date()
	if err != nil {
		date = stat.ModTime()
	}
	meta := MessageMeta{
		ID:      id,
		From:    decodeHeader(msg.Header.Get("From")),
		Subject: decodeHeader(msg.Header.Get("Subject")),
		Date:    date,
		Size:    stat.Size(),
	}
	if text, _ := extractText(textproto.MIMEHeader(msg.Header), msg.Body, 0); text != "" {
		meta.Snippet = firstLine(text, 160)
	}
	return meta, nil
}

func (s *Store) Get(id string) (*MessageDetail, error) {
	p, err := s.path(id)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, errMessageNotFound
		}
		return nil, err
	}
	msg, err := mail.ReadMessage(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	date, err := msg.Header.Date()
	if err != nil {
		info, statErr := os.Stat(p)
		if statErr != nil {
			return nil, statErr
		}
		date = info.ModTime()
	}
	text, truncated := extractText(textproto.MIMEHeader(msg.Header), msg.Body, 0)
	return &MessageDetail{
		MessageMeta: MessageMeta{
			ID: id, From: decodeHeader(msg.Header.Get("From")),
			Subject: decodeHeader(msg.Header.Get("Subject")), Date: date,
			Size: int64(len(data)), Snippet: firstLine(text, 160),
		},
		To:        decodeHeader(msg.Header.Get("To")),
		Text:      text,
		Raw:       string(data),
		Truncated: truncated,
	}, nil
}

func firstLine(s string, limit int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= limit {
		return s
	}
	return s[:limit] + "…"
}

func extractText(h textproto.MIMEHeader, body io.Reader, depth int) (string, bool) {
	contentType, params, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil || contentType == "" {
		contentType = "text/plain"
	}
	if strings.HasPrefix(contentType, "text/") {
		var reader io.Reader = body
		switch strings.ToLower(strings.TrimSpace(h.Get("Content-Transfer-Encoding"))) {
		case "base64":
			reader = base64.NewDecoder(base64.StdEncoding, body)
		case "quoted-printable":
			reader = quotedprintable.NewReader(body)
		}
		data, _ := io.ReadAll(io.LimitReader(reader, 2<<20))
		text := strings.ReplaceAll(decodeCharset(data, params["charset"]), "\r\n", "\n")
		return strings.ReplaceAll(text, "\r", "\n"), len(data) == 2<<20
	}
	if depth >= 5 || !strings.HasPrefix(contentType, "multipart/") || params["boundary"] == "" {
		return "", false
	}
	reader := multipart.NewReader(body, params["boundary"])
	for {
		part, err := reader.NextPart()
		if err != nil {
			return "", false
		}
		text, truncated := extractText(part.Header, part, depth+1)
		_ = part.Close()
		if text != "" {
			return text, truncated
		}
	}
}
