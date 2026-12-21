package main

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

var errLineTooLong = errors.New("SMTP line too long")

type SMTPServer struct {
	Domain    string
	LocalPart string
	Store     *Store
	TLSConfig *tls.Config
	MaxBytes  int64
	Timeout   time.Duration
	MaxConns  int
	Logf      func(string, ...any)
}

type smtpSession struct {
	srv      *SMTPServer
	conn     net.Conn
	reader   *bufio.Reader
	writer   *bufio.Writer
	helo     string
	mailFrom string
	rcpts    []string
	haveMail bool
	tls      bool
	deadline time.Time
}

func (s *SMTPServer) logf(format string, args ...any) {
	if s.Logf != nil {
		s.Logf(format, args...)
	}
}

func (s *SMTPServer) Serve(ln net.Listener) error {
	if s.MaxConns == 0 {
		s.MaxConns = 50
	}
	sem := make(chan struct{}, s.MaxConns)
	for {
		conn, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		select {
		case sem <- struct{}{}:
			go func() {
				defer func() { <-sem }()
				s.ServeConn(conn)
			}()
		default:
			_ = conn.Close()
		}
	}
}

func (s *SMTPServer) ServeConn(conn net.Conn) {
	defer conn.Close()
	if s.Timeout == 0 {
		s.Timeout = time.Minute
	}
	ss := &smtpSession{
		srv: s, conn: conn,
		reader:   bufio.NewReader(conn),
		writer:   bufio.NewWriter(conn),
		deadline: time.Now().Add(15 * time.Minute),
	}
	if err := ss.reply(220, "mail.alterfo.ru ESMTP Mira Mail"); err != nil {
		return
	}
	for {
		ss.conn.SetReadDeadline(ss.deadlineFor(ss.srv.Timeout))
		line, err := ss.readLine(512)
		if err != nil {
			if errors.Is(err, errLineTooLong) {
				_ = ss.reply(500, "5.5.2 line too long")
			}
			return
		}
		verb, args := splitVerb(line)
		switch strings.ToUpper(verb) {
		case "HELO":
			if strings.TrimSpace(args) == "" {
				if ss.reply(501, "5.5.4 HELO requires a hostname") != nil {
					return
				}
				continue
			}
			ss.helo = strings.TrimSpace(args)
			ss.reset()
			if ss.reply(250, ss.srv.heloName()) != nil {
				return
			}
		case "EHLO":
			if strings.TrimSpace(args) == "" {
				if ss.reply(501, "5.5.4 EHLO requires a hostname") != nil {
					return
				}
				continue
			}
			ss.helo = strings.TrimSpace(args)
			ss.reset()
			lines := []string{ss.srv.heloName(), "SIZE " + strconv.FormatInt(ss.srv.MaxBytes, 10), "8BITMIME"}
			if ss.srv.TLSConfig != nil && !ss.tls {
				lines = append(lines, "STARTTLS")
			}
			lines = append(lines, "SMTPUTF8")
			if ss.reply(250, lines...) != nil {
				return
			}
		case "STARTTLS":
			if ss.srv.TLSConfig == nil {
				if ss.reply(502, "5.5.1 STARTTLS not supported") != nil {
					return
				}
				continue
			}
			if ss.tls {
				if ss.reply(503, "5.5.1 TLS already active") != nil {
					return
				}
				continue
			}
			if ss.reply(220, "2.0.0 Ready to start TLS") != nil {
				return
			}
			ss.conn.SetDeadline(ss.deadlineFor(30 * time.Second))
			tc := tls.Server(ss.conn, ss.srv.TLSConfig)
			if err := tc.Handshake(); err != nil {
				ss.srv.logf("tls handshake failed: %v", err)
				return
			}
			ss.conn = tc
			ss.conn.SetDeadline(time.Time{})
			ss.reader = bufio.NewReader(tc)
			ss.writer = bufio.NewWriter(tc)
			ss.tls = true
			ss.helo = ""
			ss.reset()
		case "MAIL":
			if ss.haveMail {
				if ss.reply(503, "5.5.1 sender already specified") != nil {
					return
				}
				continue
			}
			addr, ok := parseFrom(args)
			if !ok {
				if ss.reply(501, "5.5.4 syntax: MAIL FROM:<address>") != nil {
					return
				}
				continue
			}
			ss.mailFrom = addr
			ss.haveMail = true
			ss.rcpts = nil
			if ss.reply(250, "2.1.0 sender ok") != nil {
				return
			}
		case "RCPT":
			if !ss.haveMail {
				if ss.reply(503, "5.5.1 send MAIL FROM first") != nil {
					return
				}
				continue
			}
			addr, ok := parseTo(args)
			if !ok {
				if ss.reply(501, "5.5.4 syntax: RCPT TO:<address>") != nil {
					return
				}
				continue
			}
			if !ss.srv.accepts(addr) {
				if ss.reply(550, "5.1.1 no such recipient here") != nil {
					return
				}
				continue
			}
			if len(ss.rcpts) >= 5 {
				if ss.reply(452, "4.5.3 too many recipients") != nil {
					return
				}
				continue
			}
			duplicate := false
			for _, rcpt := range ss.rcpts {
				if strings.EqualFold(rcpt, addr) {
					duplicate = true
					break
				}
			}
			if !duplicate {
				ss.rcpts = append(ss.rcpts, addr)
			}
			if ss.reply(250, "2.1.5 recipient ok") != nil {
				return
			}
		case "DATA":
			if len(ss.rcpts) == 0 {
				if ss.reply(503, "5.5.1 send RCPT TO first") != nil {
					return
				}
				continue
			}
			if ss.reply(354, "End data with <CR><LF>.<CR><LF>") != nil {
				return
			}
			data, err := ss.readData()
			if err != nil {
				if errors.Is(err, errMessageTooLarge) {
					if ss.reply(552, "5.3.4 message too large") == nil {
						ss.reset()
						continue
					}
				}
				return
			}
			id, err := ss.srv.Store.Save(data, ss.mailFrom, ss.rcpts,
				remoteHost(ss.conn.RemoteAddr()), ss.helo, ss.srv.heloName(), ss.tls)
			ss.reset()
			if err != nil {
				if errors.Is(err, errMailboxFull) {
					if ss.reply(452, "4.2.2 mailbox full") == nil {
						continue
					}
					return
				}
				ss.srv.logf("store message failed: %v", err)
				if ss.reply(451, "4.3.0 temporary storage failure") != nil {
					return
				}
				continue
			}
			ss.srv.logf("accepted %s from %s", id, remoteHost(ss.conn.RemoteAddr()))
			if ss.reply(250, "2.0.0 queued as "+id) != nil {
				return
			}
		case "RSET":
			ss.reset()
			if ss.reply(250, "2.0.0 reset") != nil {
				return
			}
		case "NOOP":
			if ss.reply(250, "2.0.0 ok") != nil {
				return
			}
		case "VRFY":
			if ss.reply(252, "2.1.5 cannot verify") != nil {
				return
			}
		case "QUIT":
			_ = ss.reply(221, "2.0.0 bye")
			return
		case "":
			if ss.reply(500, "5.5.2 empty command") != nil {
				return
			}
		default:
			if ss.reply(500, "5.5.1 command not recognized") != nil {
				return
			}
		}
	}
}

func (s *SMTPServer) heloName() string {
	return "mail." + s.Domain
}

func (s *SMTPServer) accepts(addr string) bool {
	at := strings.LastIndexByte(addr, '@')
	if at <= 0 || at == len(addr)-1 {
		return false
	}
	local := strings.ToLower(addr[:at])
	domain := strings.ToLower(addr[at+1:])
	if i := strings.IndexByte(local, '+'); i >= 0 {
		local = local[:i]
	}
	return local == strings.ToLower(s.LocalPart) && domain == strings.ToLower(s.Domain)
}

func (ss *smtpSession) reset() {
	ss.mailFrom = ""
	ss.rcpts = nil
	ss.haveMail = false
}

func (ss *smtpSession) reply(code int, lines ...string) error {
	if err := ss.conn.SetWriteDeadline(ss.deadlineFor(ss.srv.Timeout)); err != nil {
		return err
	}
	if len(lines) == 0 {
		lines = []string{""}
	}
	for i, line := range lines {
		sep := " "
		if i < len(lines)-1 {
			sep = "-"
		}
		if _, err := fmt.Fprintf(ss.writer, "%d%s%s\r\n", code, sep, line); err != nil {
			return err
		}
	}
	return ss.writer.Flush()
}

func (ss *smtpSession) readLine(limit int) (string, error) {
	var b strings.Builder
	for {
		frag, err := ss.reader.ReadSlice('\n')
		if b.Len()+len(frag) > limit {
			return "", errLineTooLong
		}
		if _, writeErr := b.Write(frag); writeErr != nil {
			return "", writeErr
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if err != nil {
			return "", err
		}
		break
	}
	line := strings.TrimSuffix(b.String(), "\n")
	return strings.TrimSuffix(line, "\r"), nil
}

func (ss *smtpSession) readData() ([]byte, error) {
	var body bytes.Buffer
	tooLarge := false
	for {
		ss.conn.SetReadDeadline(ss.deadlineFor(2 * time.Minute))
		line, err := ss.readLine(1024 * 1024)
		if err != nil {
			return nil, err
		}
		if line == "." {
			break
		}
		if strings.HasPrefix(line, ".") {
			line = line[1:]
		}
		if tooLarge {
			continue
		}
		if int64(body.Len()+len(line)+2) > ss.srv.MaxBytes {
			tooLarge = true
			body.Reset()
			continue
		}
		body.WriteString(line)
		body.WriteString("\r\n")
	}
	if tooLarge {
		return nil, errMessageTooLarge
	}
	return body.Bytes(), nil
}

func (ss *smtpSession) deadlineFor(d time.Duration) time.Time {
	t := time.Now().Add(d)
	if t.After(ss.deadline) {
		return ss.deadline
	}
	return t
}

func splitVerb(line string) (string, string) {
	i := strings.IndexAny(line, " \t")
	if i < 0 {
		return strings.TrimSpace(line), ""
	}
	return line[:i], strings.TrimSpace(line[i+1:])
}

func parseFrom(args string) (string, bool) {
	args = strings.TrimSpace(args)
	if len(args) < 5 || !strings.EqualFold(args[:5], "FROM:") {
		return "", false
	}
	return parsePath(args[5:], true)
}

func parseTo(args string) (string, bool) {
	args = strings.TrimSpace(args)
	if len(args) < 3 || !strings.EqualFold(args[:3], "TO:") {
		return "", false
	}
	return parsePath(args[3:], false)
}

func parsePath(s string, allowEmpty bool) (string, bool) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "<") {
		end := strings.IndexByte(s, '>')
		if end < 2 {
			if allowEmpty && end == 1 {
				return "", true
			}
			return "", false
		}
		s = s[1:end]
	} else {
		if i := strings.IndexAny(s, " \t"); i >= 0 {
			s = s[:i]
		}
		if s == "" {
			return "", false
		}
	}
	if len(s) > 320 || strings.ContainsAny(s, "\r\n\x00") {
		return "", false
	}
	return s, true
}

func remoteHost(addr net.Addr) string {
	if addr == nil {
		return ""
	}
	if host, _, err := net.SplitHostPort(addr.String()); err == nil {
		return host
	}
	return addr.String()
}
