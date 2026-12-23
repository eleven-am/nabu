package smtpfake

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	netmail "net/mail"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"testing"
)

const crlf = "\r\n"

// Image is an inline image of a received Message.
type Image struct {
	ContentID   string
	ContentType string
	Data        []byte
}

// Message is a mail the server accepted, parsed into its envelope sender and
// recipients, subject, plain-text and HTML bodies, inline images, and the content
// types of its parts.
type Message struct {
	From         string
	To           []string
	Subject      string
	Body         string
	HTML         string
	Images       []Image
	ContentTypes []string
}

// Credentials are the username and password a server built with RequireAuth accepts.
type Credentials struct {
	Username string
	Password string
}

// Option configures the Server built by New.
type Option func(*Server)

// RequireAuth makes the server advertise AUTH PLAIN and accept only credentials.
func RequireAuth(credentials Credentials) Option {
	return func(s *Server) { s.credentials = &credentials }
}

// OnConnect calls hook at the start of every client connection.
func OnConnect(hook func()) Option {
	return func(s *Server) { s.onConnect = hook }
}

// RejectRecipients makes the server answer every recipient with code and text, so no message is accepted.
func RejectRecipients(code int, text string) Option {
	return func(s *Server) { s.rejection = &reply{code: code, text: text} }
}

type reply struct {
	code int
	text string
}

// Server is a running fake SMTP server. It is safe for concurrent use.
type Server struct {
	listener    net.Listener
	credentials *Credentials
	rejection   *reply
	onConnect   func()

	mu       sync.Mutex
	messages []Message
	attempts int
}

// New starts a Server on a free loopback port, configured by options. It stops when
// the test t finishes, and fails t when it cannot listen.
func New(t *testing.T, options ...Option) *Server {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for fake smtp: %v", err)
	}
	server := &Server{listener: listener}
	for _, apply := range options {
		apply(server)
	}
	go server.accept()
	t.Cleanup(func() { _ = listener.Close() })
	return server
}

// Host returns the IP address the server listens on, without the port.
func (s *Server) Host() string {
	host, _, _ := net.SplitHostPort(s.listener.Addr().String())
	return host
}

// Port returns the port the server listens on.
func (s *Server) Port() int {
	_, port, _ := net.SplitHostPort(s.listener.Addr().String())
	number, _ := strconv.Atoi(port)
	return number
}

// Messages returns a copy of the messages accepted so far, in arrival order.
func (s *Server) Messages() []Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Message(nil), s.messages...)
}

// Attempts returns how many recipients clients have tried to add, accepted or not.
func (s *Server) Attempts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.attempts
}

func (s *Server) accept() {
	for {
		connection, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.serve(connection)
	}
}

type session struct {
	server   *Server
	reader   *bufio.Reader
	writer   io.Writer
	from     string
	to       []string
	rejected bool
}

func (s *Server) serve(connection net.Conn) {
	defer func() { _ = connection.Close() }()
	if s.onConnect != nil {
		s.onConnect()
	}
	current := &session{server: s, reader: bufio.NewReader(connection), writer: connection}
	current.say(220, "fake ESMTP ready")
	for {
		line, err := current.reader.ReadString('\n')
		if err != nil {
			return
		}
		if done := current.handle(strings.TrimRight(line, crlf)); done {
			return
		}
	}
}

func (c *session) say(code int, text string) {
	_, _ = fmt.Fprintf(c.writer, "%d %s%s", code, text, crlf)
}

func (c *session) handle(line string) (done bool) {
	verb, argument, _ := strings.Cut(line, " ")
	switch strings.ToUpper(verb) {
	case "EHLO", "HELO":
		c.greet()
	case "AUTH":
		c.authenticate(argument)
	case "MAIL":
		c.begin(argument)
	case "RCPT":
		c.addRecipient(argument)
	case "DATA":
		c.receive()
	case "RSET":
		c.from, c.to, c.rejected = "", nil, false
		c.say(250, "ok")
	case "NOOP":
		c.say(250, "ok")
	case "QUIT":
		c.say(221, "bye")
		return true
	default:
		c.say(502, "command not implemented")
	}
	return false
}

func (c *session) greet() {
	if c.server.credentials == nil {
		c.say(250, "fake")
		return
	}
	_, _ = fmt.Fprintf(c.writer, "250-fake%s250 AUTH PLAIN%s", crlf, crlf)
}

func (c *session) authenticate(argument string) {
	mechanism, encoded, _ := strings.Cut(argument, " ")
	if c.server.credentials == nil || !strings.EqualFold(mechanism, "PLAIN") {
		c.say(504, "mechanism not supported")
		return
	}
	if encoded == "" {
		c.say(334, "")
		line, err := c.reader.ReadString('\n')
		if err != nil {
			return
		}
		encoded = strings.TrimRight(line, crlf)
	}
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		c.say(501, "bad encoding")
		return
	}
	parts := strings.Split(string(decoded), "\x00")
	if len(parts) != 3 || parts[1] != c.server.credentials.Username || parts[2] != c.server.credentials.Password {
		c.say(535, "authentication failed")
		return
	}
	c.say(235, "authenticated")
}

func (c *session) begin(argument string) {
	c.from = addressIn(argument)
	c.say(250, "ok")
}

func (c *session) addRecipient(argument string) {
	c.server.mu.Lock()
	c.server.attempts++
	c.server.mu.Unlock()
	if rejection := c.server.rejection; rejection != nil {
		c.rejected = true
		c.say(rejection.code, rejection.text)
		return
	}
	c.to = append(c.to, addressIn(argument))
	c.say(250, "ok")
}

func (c *session) receive() {
	if c.rejected || len(c.to) == 0 {
		c.say(503, "no valid recipients")
		return
	}
	c.say(354, "end data with <CR><LF>.<CR><LF>")
	raw, err := c.readData()
	if err != nil {
		return
	}
	message, err := parse(c.from, c.to, raw)
	if err != nil {
		c.say(554, "unparseable message")
		return
	}
	c.server.mu.Lock()
	c.server.messages = append(c.server.messages, message)
	c.server.mu.Unlock()
	c.say(250, "queued")
}

func (c *session) readData() ([]byte, error) {
	var data bytes.Buffer
	for {
		line, err := c.reader.ReadString('\n')
		if err != nil {
			return nil, err
		}
		if line == "."+crlf {
			return data.Bytes(), nil
		}
		data.WriteString(strings.TrimPrefix(line, "."))
	}
}

func parse(from string, to []string, raw []byte) (Message, error) {
	parsed, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return Message{}, err
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(parsed.Header.Get("Subject"))
	if err != nil {
		return Message{}, err
	}
	message := Message{From: from, To: to, Subject: subject}
	if err = message.readPart(textproto.MIMEHeader(parsed.Header), parsed.Body); err != nil {
		return Message{}, err
	}
	return message, nil
}

func (m *Message) readPart(header textproto.MIMEHeader, body io.Reader) error {
	mediaType, parameters, err := mime.ParseMediaType(header.Get("Content-Type"))
	if err != nil {
		mediaType = "text/plain"
	}
	m.ContentTypes = append(m.ContentTypes, mediaType)
	if strings.HasPrefix(mediaType, "multipart/") {
		return m.readParts(multipart.NewReader(body, parameters["boundary"]))
	}
	data, err := decodedBody(header.Get("Content-Transfer-Encoding"), body)
	if err != nil {
		return err
	}
	switch {
	case strings.HasPrefix(mediaType, "image/"):
		m.Images = append(m.Images, Image{ContentID: strings.Trim(header.Get("Content-ID"), "<>"), ContentType: mediaType, Data: data})
	case mediaType == "text/html":
		m.HTML = strings.TrimRight(string(data), crlf)
	default:
		m.Body = strings.TrimRight(string(data), crlf)
	}
	return nil
}

func (m *Message) readParts(reader *multipart.Reader) error {
	for {
		part, err := reader.NextRawPart()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if err = m.readPart(part.Header, part); err != nil {
			return err
		}
	}
}

func decodedBody(encoding string, body io.Reader) ([]byte, error) {
	switch strings.ToLower(encoding) {
	case "quoted-printable":
		body = quotedprintable.NewReader(body)
	case "base64":
		body = base64.NewDecoder(base64.StdEncoding, body)
	}
	return io.ReadAll(body)
}

func addressIn(argument string) string {
	_, rest, _ := strings.Cut(argument, "<")
	address, _, _ := strings.Cut(rest, ">")
	return address
}
