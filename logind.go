package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

const busSocket = "/run/dbus/system_bus_socket"

var (
	errBusOpen = errors.New("cannot open system bus")
)

type msgBuf struct{ buf []byte }

func (m *msgBuf) pad(n int) {
	for len(m.buf)%n != 0 {
		m.buf = append(m.buf, 0)
	}
}

func (m *msgBuf) u32(v uint32) {
	m.pad(4)
	m.buf = append(m.buf, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
}

func (m *msgBuf) str(s string) {
	m.pad(4)
	m.u32(uint32(len(s)))
	m.buf = append(m.buf, s...)
	m.pad(4)
}

func (m *msgBuf) strWire(s string) {
	m.pad(4)
	m.u32(uint32(len(s)))
	m.buf = append(m.buf, s...)
	m.buf = append(m.buf, 0)
	m.pad(4)
}

func (m *msgBuf) sigVal(s string) {
	m.pad(4)
	m.buf = append(m.buf, byte(len(s)))
	m.buf = append(m.buf, s...)
	m.buf = append(m.buf, 0)
}

func (m *msgBuf) strLast(s string) {
	m.pad(4)
	m.u32(uint32(len(s)))
	m.buf = append(m.buf, s...)
	m.buf = append(m.buf, 0)
}

func (m *msgBuf) field(code byte, sig string, write func()) {
	m.pad(8)
	m.buf = append(m.buf, code)
	m.buf = append(m.buf, byte(len(sig)))
	m.buf = append(m.buf, sig...)
	m.buf = append(m.buf, 0)
	m.pad(4)
	write()
}

type busClient struct {
	conn   net.Conn
	serial uint32
}

func dialBus() (*busClient, error) {
	conn, err := net.Dial("unix", busSocket)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errBusOpen, err)
	}
	c := &busClient{conn: conn}
	if err := c.auth(); err != nil {
		conn.Close()
		return nil, err
	}
	if _, err := c.call("org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus", "Hello", "", nil); err != nil {
		conn.Close()
		return nil, err
	}
	return c, nil
}

func (c *busClient) close() { c.conn.Close() }

func (c *busClient) auth() error {
	if _, err := c.conn.Write([]byte("\x00AUTH EXTERNAL\r\nDATA\r\nNEGOTIATE_UNIX_FD\r\nBEGIN\r\n")); err != nil {
		return err
	}
	for i := 0; i < 3; i++ {
		line, err := readLine(c.conn)
		if err != nil {
			return err
		}
		if strings.HasPrefix(line, "REJECTED") || strings.HasPrefix(line, "ERROR") {
			return fmt.Errorf("dbus auth: %s", line)
		}
		if i == 1 && !strings.HasPrefix(line, "OK ") {
			return fmt.Errorf("dbus auth: unexpected reply %q", line)
		}
	}
	return nil
}

func readLine(r io.Reader) (string, error) {
	buf := make([]byte, 0, 64)
	one := make([]byte, 1)
	for {
		if _, err := io.ReadFull(r, one); err != nil {
			return "", err
		}
		if one[0] == '\n' {
			return string(buf), nil
		}
		buf = append(buf, one[0])
		if len(buf) > 256 {
			return "", fmt.Errorf("dbus auth line too long")
		}
	}
}

func (c *busClient) call(dest, path, iface, member, sig string, body []byte) ([]byte, error) {
	c.serial++
	msg := buildMessage(c.serial, dest, path, iface, member, sig, body)
	if err := c.conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return nil, err
	}
	if _, err := c.conn.Write(msg); err != nil {
		return nil, err
	}
	return c.readReply()
}

func buildMessage(serial uint32, dest, path, iface, member, sig string, body []byte) []byte {
	b := &msgBuf{}
	b.buf = append(b.buf, 'l', 1, 0, 1)
	bodyLenPos := len(b.buf)
	b.buf = append(b.buf, 0, 0, 0, 0)
	b.u32(serial)
	arrLenPos := len(b.buf)
	b.buf = append(b.buf, 0, 0, 0, 0)

	type hf struct {
		code byte
		sig  string
		val  string
	}
	fields := []hf{{1, "o", path}, {3, "s", member}}
	if iface != "" {
		fields = append(fields, hf{2, "s", iface})
	}
	if dest != "" {
		fields = append(fields, hf{6, "s", dest})
	}
	if sig != "" {
		fields = append(fields, hf{8, "g", sig})
	}
	for i, f := range fields {
		var write func()
		switch f.sig {
		case "g":
			write = func() { b.sigVal(f.val) }
		default:
			if i == len(fields)-1 {
				write = func() { b.strLast(f.val) }
			} else {
				write = func() { b.str(f.val) }
			}
		}
		b.field(f.code, f.sig, write)
	}

	fieldsLen := len(b.buf) - arrLenPos - 4
	binary.LittleEndian.PutUint32(b.buf[arrLenPos:], uint32(fieldsLen))
	b.pad(8)
	binary.LittleEndian.PutUint32(b.buf[bodyLenPos:], uint32(len(body)))
	return append(b.buf, body...)
}

func (c *busClient) readReply() ([]byte, error) {
	for {
		head := make([]byte, 16)
		if _, err := io.ReadFull(c.conn, head); err != nil {
			return nil, err
		}
		bodyLen := binary.LittleEndian.Uint32(head[4:8])
		arrLen := binary.LittleEndian.Uint32(head[12:16])
		fields := make([]byte, arrLen)
		if _, err := io.ReadFull(c.conn, fields); err != nil {
			return nil, err
		}
		pos := 16 + arrLen
		for pos%8 != 0 {
			var one [1]byte
			if _, err := io.ReadFull(c.conn, one[:]); err != nil {
				return nil, err
			}
			pos++
		}
		body := make([]byte, bodyLen)
		if _, err := io.ReadFull(c.conn, body); err != nil {
			return nil, err
		}
		switch head[1] {
		case 2:
			return body, nil
		case 3:
			return nil, fmt.Errorf("dbus error: %s", parseErrorName(fields))
		case 4:
			continue // signal, skip
		default:
			return nil, fmt.Errorf("dbus: unexpected message type %d", head[1])
		}
	}
}

func parseErrorName(fields []byte) string {
	pos := 0
	for pos+2 <= len(fields) {
		code := fields[pos]
		slen := int(fields[pos+1])
		if pos+2+slen >= len(fields) {
			break
		}
		sig := string(fields[pos+2 : pos+2+slen])
		v := pos + 2 + slen + 1
		for v%4 != 0 {
			v++
		}
		consumed, val := parseFieldValue(fields[v:], sig)
		if code == 4 {
			return val
		}
		pos = v + consumed
	}
	return "unknown"
}

func parseFieldValue(b []byte, sig string) (int, string) {
	switch sig {
	case "s", "o":
		if len(b) < 4 {
			return len(b), ""
		}
		l := int(binary.LittleEndian.Uint32(b))
		if len(b) < 4+l {
			return len(b), ""
		}
		return 4 + l, string(b[4 : 4+l])
	case "g":
		if len(b) < 1 {
			return 0, ""
		}
		l := int(b[0])
		if len(b) < 1+l+1 {
			return len(b), ""
		}
		n := 1 + l + 1
		for n%4 != 0 {
			n++
		}
		return n, string(b[1 : 1+l])
	case "u", "t":
		return 8, ""
	case "y":
		return 1, ""
	default:
		return len(b), ""
	}
}

func setViaLogind(value int) error {
	c, err := dialBus()
	if err != nil {
		return err
	}
	defer c.close()
	body := &msgBuf{}
	body.strWire("leds")
	body.strWire("platform::kbd_backlight")
	body.u32(uint32(value))
	_, err = c.call("org.freedesktop.login1",
		"/org/freedesktop/login1/session/auto",
		"org.freedesktop.login1.Session", "SetBrightness", "ssu", body.buf)
	return err
}
