package tray

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// A small D-Bus client, enough to put an icon in the tray of a Linux desktop: connect to the
// session bus, authenticate, call methods, answer the calls a tray makes, and send signals.
// It follows the D-Bus specification (https://dbus.freedesktop.org/doc/dbus-specification.html)
// for the wire format, and writes little-endian messages. It has no file descriptor passing and
// no other authentication than EXTERNAL, which is what a session bus on Linux offers.
//
// It is plain Go with no system calls of its own, so it builds and is tested on every system.

// Message types.
const (
	typeMethodCall   = 1
	typeMethodReturn = 2
	typeError        = 3
	typeSignal       = 4
)

// Message flags.
const flagNoReplyExpected = 1

// Header fields.
const (
	fieldPath        = 1
	fieldInterface   = 2
	fieldMember      = 3
	fieldErrorName   = 4
	fieldReplySerial = 5
	fieldDestination = 6
	fieldSender      = 7
	fieldSignature   = 8
	fieldUnixFDs     = 9
)

// The longest message the specification allows.
const maxMessage = 1 << 27

// objectPath is a D-Bus object path ("o").
type objectPath string

// signature is a D-Bus type signature as a value ("g").
type signature string

// variant is a value of any type with its signature ("v").
type variant struct {
	sig   string
	value any
}

// dictEntry is one entry of a dictionary ("{kv}").
type dictEntry struct {
	key, value any
}

// message is one D-Bus message.
type message struct {
	kind        byte
	flags       byte
	serial      uint32
	path        objectPath
	iface       string
	member      string
	errorName   string
	replySerial uint32
	destination string
	sender      string
	sig         string
	body        []any
}

// MARK: Signatures

// splitType takes the first complete type off a signature.
func splitType(sig string) (first, rest string, err error) {
	if sig == "" {
		return "", "", errors.New("dbus: empty signature")
	}
	end, err := typeEnd(sig, 0, 0)
	if err != nil {
		return "", "", err
	}
	return sig[:end], sig[end:], nil
}

// typeEnd is where the complete type that starts at index ends.
func typeEnd(sig string, index, depth int) (int, error) {
	if depth > 64 {
		return 0, errors.New("dbus: signature nests too deeply")
	}
	if index >= len(sig) {
		return 0, errors.New("dbus: incomplete signature " + strconv.Quote(sig))
	}
	switch sig[index] {
	case 'y', 'b', 'n', 'q', 'i', 'u', 'x', 't', 'd', 's', 'o', 'g', 'v', 'h':
		return index + 1, nil
	case 'a':
		// A dictionary entry exists only as the element of an array, and its key is a basic type.
		if index+1 < len(sig) && sig[index+1] == '{' {
			if index+2 >= len(sig) || !strings.ContainsRune("ybnqiuxtdsogh", rune(sig[index+2])) {
				return 0, errors.New("dbus: bad dictionary key in " + strconv.Quote(sig))
			}
			value, err := typeEnd(sig, index+3, depth+1)
			if err != nil {
				return 0, err
			}
			if value >= len(sig) || sig[value] != '}' {
				return 0, errors.New("dbus: bad dictionary entry in " + strconv.Quote(sig))
			}
			return value + 1, nil
		}
		return typeEnd(sig, index+1, depth+1)
	case '(':
		next := index + 1
		for {
			if next >= len(sig) {
				return 0, errors.New("dbus: unclosed struct in " + strconv.Quote(sig))
			}
			if sig[next] == ')' {
				if next == index+1 {
					return 0, errors.New("dbus: empty struct in " + strconv.Quote(sig))
				}
				return next + 1, nil
			}
			end, err := typeEnd(sig, next, depth+1)
			if err != nil {
				return 0, err
			}
			next = end
		}
	}
	return 0, fmt.Errorf("dbus: unknown type %q in %q", sig[index], sig)
}

// splitTypes is every complete type of a signature, in order.
func splitTypes(sig string) ([]string, error) {
	var types []string
	for sig != "" {
		first, rest, err := splitType(sig)
		if err != nil {
			return nil, err
		}
		types = append(types, first)
		sig = rest
	}
	return types, nil
}

// alignment is how a value of the type that starts sig is aligned.
func alignment(sig string) int {
	switch sig[0] {
	case 'y', 'g', 'v':
		return 1
	case 'n', 'q':
		return 2
	case 'x', 't', 'd', '(', '{':
		return 8
	}
	return 4
}

// MARK: Encoding

// encoder writes values in little-endian order. Offsets count from the start of what it
// writes, which is aligned to 8 in a message, so alignment works out the same.
type encoder struct {
	buf []byte
}

func (e *encoder) align(n int) {
	for len(e.buf)%n != 0 {
		e.buf = append(e.buf, 0)
	}
}

func (e *encoder) uint32(value uint32) {
	e.align(4)
	e.buf = binary.LittleEndian.AppendUint32(e.buf, value)
}

// value writes v as the single complete type sig.
func (e *encoder) value(sig string, v any) error {
	switch sig[0] {
	case 'y':
		number, ok := wholeNumber(v)
		if !ok || number < 0 || number > math.MaxUint8 {
			return mismatch(sig, v)
		}
		e.buf = append(e.buf, byte(number))
	case 'b':
		flag, ok := v.(bool)
		if !ok {
			return mismatch(sig, v)
		}
		if flag {
			e.uint32(1)
		} else {
			e.uint32(0)
		}
	case 'n', 'q':
		number, ok := wholeNumber(v)
		if !ok || (sig[0] == 'n' && (number < math.MinInt16 || number > math.MaxInt16)) || (sig[0] == 'q' && (number < 0 || number > math.MaxUint16)) {
			return mismatch(sig, v)
		}
		e.align(2)
		e.buf = binary.LittleEndian.AppendUint16(e.buf, uint16(number))
	case 'i', 'u', 'h':
		number, ok := wholeNumber(v)
		if !ok || (sig[0] == 'i' && (number < math.MinInt32 || number > math.MaxInt32)) || (sig[0] != 'i' && (number < 0 || number > math.MaxUint32)) {
			return mismatch(sig, v)
		}
		e.uint32(uint32(number))
	case 'x', 't':
		number, ok := wholeNumber(v)
		if !ok || (sig[0] == 't' && number < 0) {
			return mismatch(sig, v)
		}
		e.align(8)
		e.buf = binary.LittleEndian.AppendUint64(e.buf, uint64(number))
	case 'd':
		number, ok := v.(float64)
		if !ok {
			return mismatch(sig, v)
		}
		e.align(8)
		e.buf = binary.LittleEndian.AppendUint64(e.buf, math.Float64bits(number))
	case 's', 'o':
		var text string
		switch value := v.(type) {
		case string:
			text = value
		case objectPath:
			text = string(value)
		default:
			return mismatch(sig, v)
		}
		if strings.IndexByte(text, 0) >= 0 {
			return errors.New("dbus: a string cannot hold NUL")
		}
		e.uint32(uint32(len(text)))
		e.buf = append(e.buf, text...)
		e.buf = append(e.buf, 0)
	case 'g':
		var text string
		switch value := v.(type) {
		case string:
			text = value
		case signature:
			text = string(value)
		default:
			return mismatch(sig, v)
		}
		if len(text) > 255 {
			return errors.New("dbus: signature too long")
		}
		e.buf = append(e.buf, byte(len(text)))
		e.buf = append(e.buf, text...)
		e.buf = append(e.buf, 0)
	case 'v':
		inner, ok := v.(variant)
		if !ok {
			return mismatch(sig, v)
		}
		first, rest, err := splitType(inner.sig)
		if err != nil || rest != "" {
			return fmt.Errorf("dbus: a variant holds one complete type, not %q", inner.sig)
		}
		if err := e.value("g", first); err != nil {
			return err
		}
		return e.value(first, inner.value)
	case 'a':
		element := sig[1:]
		e.uint32(0)
		lengthAt := len(e.buf) - 4
		e.align(alignment(element))
		start := len(e.buf)
		switch values := v.(type) {
		case []byte:
			if element != "y" {
				return mismatch(sig, v)
			}
			e.buf = append(e.buf, values...)
		case []any:
			for _, item := range values {
				if err := e.value(element, item); err != nil {
					return err
				}
			}
		case []string:
			for _, item := range values {
				if err := e.value(element, item); err != nil {
					return err
				}
			}
		case []int32:
			for _, item := range values {
				if err := e.value(element, item); err != nil {
					return err
				}
			}
		case []dictEntry:
			for _, item := range values {
				if err := e.value(element, item); err != nil {
					return err
				}
			}
		default:
			return mismatch(sig, v)
		}
		if len(e.buf)-start > 1<<26 {
			return errors.New("dbus: array too long")
		}
		binary.LittleEndian.PutUint32(e.buf[lengthAt:], uint32(len(e.buf)-start))
	case '(':
		fields, ok := v.([]any)
		if !ok {
			return mismatch(sig, v)
		}
		types, err := splitTypes(sig[1 : len(sig)-1])
		if err != nil {
			return err
		}
		if len(types) != len(fields) {
			return fmt.Errorf("dbus: struct %s has %d fields, got %d", sig, len(types), len(fields))
		}
		e.align(8)
		for index, field := range fields {
			if err := e.value(types[index], field); err != nil {
				return err
			}
		}
	case '{':
		entry, ok := v.(dictEntry)
		if !ok {
			return mismatch(sig, v)
		}
		key, rest, err := splitType(sig[1 : len(sig)-1])
		if err != nil {
			return err
		}
		e.align(8)
		if err := e.value(key, entry.key); err != nil {
			return err
		}
		return e.value(rest, entry.value)
	default:
		return fmt.Errorf("dbus: cannot write type %q", sig)
	}
	return nil
}

// values writes each value as the next complete type of sig.
func (e *encoder) values(sig string, values []any) error {
	types, err := splitTypes(sig)
	if err != nil {
		return err
	}
	if len(types) != len(values) {
		return fmt.Errorf("dbus: signature %q has %d values, got %d", sig, len(types), len(values))
	}
	for index, value := range values {
		if err := e.value(types[index], value); err != nil {
			return err
		}
	}
	return nil
}

func wholeNumber(v any) (int64, bool) {
	switch number := v.(type) {
	case int:
		return int64(number), true
	case int8:
		return int64(number), true
	case int16:
		return int64(number), true
	case int32:
		return int64(number), true
	case int64:
		return number, true
	case uint8:
		return int64(number), true
	case uint16:
		return int64(number), true
	case uint32:
		return int64(number), true
	case uint64:
		if number > math.MaxInt64 {
			return 0, false
		}
		return int64(number), true
	}
	return 0, false
}

func mismatch(sig string, v any) error {
	return fmt.Errorf("dbus: cannot write %T as %q", v, sig)
}

// MARK: Decoding

// decoder reads values. Offsets count from the start of the message.
type decoder struct {
	buf   []byte
	pos   int
	order binary.ByteOrder
	depth int
}

var errShort = errors.New("dbus: message ends early")

func (d *decoder) align(n int) error {
	next := (d.pos + n - 1) / n * n
	if next > len(d.buf) {
		return errShort
	}
	d.pos = next
	return nil
}

func (d *decoder) take(n int) ([]byte, error) {
	if n < 0 || d.pos+n > len(d.buf) {
		return nil, errShort
	}
	part := d.buf[d.pos : d.pos+n]
	d.pos += n
	return part, nil
}

func (d *decoder) uint32() (uint32, error) {
	if err := d.align(4); err != nil {
		return 0, err
	}
	raw, err := d.take(4)
	if err != nil {
		return 0, err
	}
	return d.order.Uint32(raw), nil
}

// value reads one value of the single complete type sig. Integers come back as the Go type of
// their size (int32, uint32, ...), strings as string, object paths as objectPath, signatures
// as signature, arrays as []any ([]byte for "ay"), structs as []any, dictionary entries as
// dictEntry and variants as variant.
func (d *decoder) value(sig string) (any, error) {
	d.depth++
	defer func() { d.depth-- }()
	if d.depth > 64 {
		return nil, errors.New("dbus: value nests too deeply")
	}
	switch sig[0] {
	case 'y':
		raw, err := d.take(1)
		if err != nil {
			return nil, err
		}
		return raw[0], nil
	case 'b':
		value, err := d.uint32()
		if err != nil {
			return nil, err
		}
		if value > 1 {
			return nil, errors.New("dbus: a boolean is 0 or 1")
		}
		return value == 1, nil
	case 'n', 'q':
		if err := d.align(2); err != nil {
			return nil, err
		}
		raw, err := d.take(2)
		if err != nil {
			return nil, err
		}
		if sig[0] == 'n' {
			return int16(d.order.Uint16(raw)), nil
		}
		return d.order.Uint16(raw), nil
	case 'i':
		value, err := d.uint32()
		return int32(value), err
	case 'u', 'h':
		return d.uint32()
	case 'x', 't', 'd':
		if err := d.align(8); err != nil {
			return nil, err
		}
		raw, err := d.take(8)
		if err != nil {
			return nil, err
		}
		value := d.order.Uint64(raw)
		switch sig[0] {
		case 'x':
			return int64(value), nil
		case 'd':
			return math.Float64frombits(value), nil
		}
		return value, nil
	case 's', 'o':
		length, err := d.uint32()
		if err != nil {
			return nil, err
		}
		raw, err := d.take(int(length) + 1)
		if err != nil {
			return nil, err
		}
		if raw[length] != 0 {
			return nil, errors.New("dbus: string without its NUL")
		}
		if sig[0] == 'o' {
			return objectPath(raw[:length]), nil
		}
		return string(raw[:length]), nil
	case 'g':
		text, err := d.signatureText()
		return signature(text), err
	case 'v':
		inner, err := d.signatureText()
		if err != nil {
			return nil, err
		}
		first, rest, err := splitType(inner)
		if err != nil || rest != "" {
			return nil, fmt.Errorf("dbus: a variant holds one complete type, not %q", inner)
		}
		value, err := d.value(first)
		return variant{sig: first, value: value}, err
	case 'a':
		length, err := d.uint32()
		if err != nil {
			return nil, err
		}
		if length > 1<<26 {
			return nil, errors.New("dbus: array too long")
		}
		element := sig[1:]
		if err := d.align(alignment(element)); err != nil {
			return nil, err
		}
		end := d.pos + int(length)
		if end > len(d.buf) {
			return nil, errShort
		}
		if element == "y" {
			raw, _ := d.take(int(length))
			return append([]byte(nil), raw...), nil
		}
		items := []any{}
		for d.pos < end {
			item, err := d.value(element)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		if d.pos != end {
			return nil, errors.New("dbus: array length does not match its elements")
		}
		return items, nil
	case '(':
		if err := d.align(8); err != nil {
			return nil, err
		}
		types, err := splitTypes(sig[1 : len(sig)-1])
		if err != nil {
			return nil, err
		}
		fields := make([]any, 0, len(types))
		for _, field := range types {
			value, err := d.value(field)
			if err != nil {
				return nil, err
			}
			fields = append(fields, value)
		}
		return fields, nil
	case '{':
		if err := d.align(8); err != nil {
			return nil, err
		}
		key, rest, err := splitType(sig[1 : len(sig)-1])
		if err != nil {
			return nil, err
		}
		k, err := d.value(key)
		if err != nil {
			return nil, err
		}
		v, err := d.value(rest)
		if err != nil {
			return nil, err
		}
		return dictEntry{key: k, value: v}, nil
	}
	return nil, fmt.Errorf("dbus: cannot read type %q", sig)
}

func (d *decoder) signatureText() (string, error) {
	raw, err := d.take(1)
	if err != nil {
		return "", err
	}
	length := int(raw[0])
	text, err := d.take(length + 1)
	if err != nil {
		return "", err
	}
	if text[length] != 0 {
		return "", errors.New("dbus: signature without its NUL")
	}
	return string(text[:length]), nil
}

// MARK: Messages

// marshal is the message as it goes on the wire.
func (m *message) marshal() ([]byte, error) {
	var body encoder
	if err := body.values(m.sig, m.body); err != nil {
		return nil, err
	}
	var fields []any
	addString := func(code byte, sig, value string) {
		if value != "" {
			var v any = value
			switch sig {
			case "o":
				v = objectPath(value)
			case "g":
				v = signature(value)
			}
			fields = append(fields, []any{code, variant{sig: sig, value: v}})
		}
	}
	addString(fieldPath, "o", string(m.path))
	addString(fieldInterface, "s", m.iface)
	addString(fieldMember, "s", m.member)
	addString(fieldErrorName, "s", m.errorName)
	if m.replySerial != 0 {
		fields = append(fields, []any{byte(fieldReplySerial), variant{sig: "u", value: m.replySerial}})
	}
	addString(fieldDestination, "s", m.destination)
	addString(fieldSender, "s", m.sender)
	addString(fieldSignature, "g", m.sig)

	header := encoder{buf: []byte{'l', m.kind, m.flags, 1}}
	header.uint32(uint32(len(body.buf)))
	header.uint32(m.serial)
	if err := header.value("a(yv)", fields); err != nil {
		return nil, err
	}
	header.align(8)
	if len(header.buf)+len(body.buf) > maxMessage {
		return nil, errors.New("dbus: message too long")
	}
	return append(header.buf, body.buf...), nil
}

// readMessage reads one message from r.
func readMessage(r io.Reader) (*message, error) {
	fixed := make([]byte, 16)
	if _, err := io.ReadFull(r, fixed); err != nil {
		return nil, err
	}
	var order binary.ByteOrder
	switch fixed[0] {
	case 'l':
		order = binary.LittleEndian
	case 'B':
		order = binary.BigEndian
	default:
		return nil, errors.New("dbus: unknown byte order")
	}
	if fixed[3] != 1 {
		return nil, errors.New("dbus: unknown protocol version")
	}
	bodyLength := order.Uint32(fixed[4:8])
	fieldsLength := order.Uint32(fixed[12:16])
	if bodyLength > maxMessage || fieldsLength > maxMessage {
		return nil, errors.New("dbus: message too long")
	}
	headerLength := (16 + int(fieldsLength) + 7) / 8 * 8
	total := headerLength + int(bodyLength)
	if total > maxMessage {
		return nil, errors.New("dbus: message too long")
	}
	whole := make([]byte, total)
	copy(whole, fixed)
	if _, err := io.ReadFull(r, whole[16:]); err != nil {
		return nil, err
	}
	m := &message{kind: fixed[1], flags: fixed[2], serial: order.Uint32(fixed[8:12])}
	header := &decoder{buf: whole[:16+int(fieldsLength)], pos: 12, order: order}
	fields, err := header.value("a(yv)")
	if err != nil {
		return nil, err
	}
	for _, raw := range fields.([]any) {
		field := raw.([]any)
		code, _ := field[0].(byte)
		value := field[1].(variant).value
		text, _ := value.(string)
		switch code {
		case fieldPath:
			path, _ := value.(objectPath)
			m.path = path
		case fieldInterface:
			m.iface = text
		case fieldMember:
			m.member = text
		case fieldErrorName:
			m.errorName = text
		case fieldReplySerial:
			m.replySerial, _ = value.(uint32)
		case fieldDestination:
			m.destination = text
		case fieldSender:
			m.sender = text
		case fieldSignature:
			sig, _ := value.(signature)
			m.sig = string(sig)
		case fieldUnixFDs:
			if count, _ := value.(uint32); count > 0 {
				return nil, errors.New("dbus: file descriptors are not supported")
			}
		}
	}
	body := &decoder{buf: whole, pos: headerLength, order: order}
	types, err := splitTypes(m.sig)
	if err != nil {
		return nil, err
	}
	for _, sig := range types {
		value, err := body.value(sig)
		if err != nil {
			return nil, err
		}
		m.body = append(m.body, value)
	}
	if body.pos != len(whole) {
		return nil, errors.New("dbus: body longer than its signature")
	}
	return m, nil
}

// MARK: Connection

// busError is an error message a call was answered with.
type busError struct {
	name, text string
}

func (e *busError) Error() string {
	if e.text == "" {
		return e.name
	}
	return e.name + ": " + e.text
}

// busConn is a connection to a message bus.
type busConn struct {
	conn    net.Conn
	reader  *bufio.Reader
	writing sync.Mutex
	serial  atomic.Uint32

	lock    sync.Mutex
	pending map[uint32]chan *message
	// Receives every method call and signal, on the reading goroutine, one at a time. It
	// may answer, but must not wait for an answer itself.
	handler func(*message)
	// The unique name the bus gave this connection.
	name string

	done    chan struct{}
	failure error
}

// sessionBusAddresses is where the session bus listens, as DBUS_SESSION_BUS_ADDRESS says, or
// the usual place under XDG_RUNTIME_DIR (or /run/user/<uid>) when it says nothing. Only unix
// sockets are taken: a path, or an abstract name (written with a leading @, as Go dials it).
func sessionBusAddresses(getenv func(string) string, uid int) []string {
	given := getenv("DBUS_SESSION_BUS_ADDRESS")
	if given == "" {
		folder := getenv("XDG_RUNTIME_DIR")
		if folder == "" && uid >= 0 {
			folder = "/run/user/" + strconv.Itoa(uid)
		}
		if folder == "" {
			return nil
		}
		return []string{strings.TrimRight(folder, "/") + "/bus"}
	}
	var sockets []string
	for _, address := range strings.Split(given, ";") {
		transport, parameters, found := strings.Cut(address, ":")
		if !found || transport != "unix" {
			continue
		}
		values := map[string]string{}
		for _, pair := range strings.Split(parameters, ",") {
			key, value, _ := strings.Cut(pair, "=")
			unescaped, err := unescapeAddress(value)
			if err != nil {
				continue
			}
			values[key] = unescaped
		}
		switch {
		case values["path"] != "":
			sockets = append(sockets, values["path"])
		case values["abstract"] != "":
			sockets = append(sockets, "@"+values["abstract"])
		}
	}
	return sockets
}

// unescapeAddress undoes the %xx escaping of an address value.
func unescapeAddress(value string) (string, error) {
	var out strings.Builder
	for index := 0; index < len(value); index++ {
		if value[index] != '%' {
			out.WriteByte(value[index])
			continue
		}
		if index+2 >= len(value) {
			return "", errors.New("dbus: bad escape in address")
		}
		raw, err := hex.DecodeString(value[index+1 : index+3])
		if err != nil {
			return "", err
		}
		out.WriteByte(raw[0])
		index += 2
	}
	return out.String(), nil
}

// dialSessionBus connects to the session bus and says hello.
func dialSessionBus(getenv func(string) string) (*busConn, error) {
	sockets := sessionBusAddresses(getenv, os.Getuid())
	if len(sockets) == 0 {
		return nil, errors.New("dbus: no session bus address")
	}
	var last error
	for _, socket := range sockets {
		raw, err := net.DialTimeout("unix", socket, 2*time.Second)
		if err != nil {
			last = err
			continue
		}
		bus, err := startBus(raw, os.Getuid())
		if err != nil {
			raw.Close()
			last = err
			continue
		}
		return bus, nil
	}
	return nil, last
}

// startBus authenticates on a fresh connection, starts reading and asks the bus for a name.
func startBus(raw net.Conn, uid int) (*busConn, error) {
	_ = raw.SetDeadline(time.Now().Add(5 * time.Second))
	reader := bufio.NewReader(raw)
	// A NUL byte first, then EXTERNAL with the user id as hexadecimal ASCII: the bus checks it
	// against the credentials of the socket.
	identity := hex.EncodeToString([]byte(strconv.Itoa(uid)))
	if _, err := io.WriteString(raw, "\x00AUTH EXTERNAL "+identity+"\r\n"); err != nil {
		return nil, err
	}
	line, err := reader.ReadString('\n')
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(line, "OK ") {
		return nil, errors.New("dbus: the bus refused to authenticate: " + strings.TrimSpace(line))
	}
	if _, err := io.WriteString(raw, "BEGIN\r\n"); err != nil {
		return nil, err
	}
	_ = raw.SetDeadline(time.Time{})

	bus := &busConn{conn: raw, reader: reader, pending: map[uint32]chan *message{}, done: make(chan struct{})}
	go bus.read()
	reply, err := bus.call("org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus", "Hello", "")
	if err != nil {
		bus.close()
		return nil, err
	}
	name, ok := firstString(reply)
	if !ok {
		bus.close()
		return nil, errors.New("dbus: Hello gave no name")
	}
	bus.name = name
	return bus, nil
}

// setHandler sets what receives method calls and signals.
func (b *busConn) setHandler(handler func(*message)) {
	b.lock.Lock()
	defer b.lock.Unlock()
	b.handler = handler
}

// read reads messages until the connection fails or is closed.
func (b *busConn) read() {
	var failure error
	for {
		m, err := readMessage(b.reader)
		if err != nil {
			failure = err
			break
		}
		switch m.kind {
		case typeMethodReturn, typeError:
			b.lock.Lock()
			waiting := b.pending[m.replySerial]
			delete(b.pending, m.replySerial)
			b.lock.Unlock()
			if waiting != nil {
				waiting <- m
			}
		case typeMethodCall, typeSignal:
			b.lock.Lock()
			handler := b.handler
			b.lock.Unlock()
			if handler != nil {
				handler(m)
			} else if m.kind == typeMethodCall && m.flags&flagNoReplyExpected == 0 {
				_ = b.replyError(m, "org.freedesktop.DBus.Error.UnknownObject", "No object here.")
			}
		}
	}
	// Under the lock, so a call either finds the connection over or is in pending here.
	b.lock.Lock()
	b.failure = failure
	for serial, waiting := range b.pending {
		close(waiting)
		delete(b.pending, serial)
	}
	close(b.done)
	b.lock.Unlock()
}

// send writes a message, giving it the next serial number.
func (b *busConn) send(m *message) (uint32, error) {
	b.writing.Lock()
	defer b.writing.Unlock()
	m.serial = b.serial.Add(1)
	data, err := m.marshal()
	if err != nil {
		return 0, err
	}
	_ = b.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err = b.conn.Write(data)
	return m.serial, err
}

// callTimeout is how long a call waits for its answer.
const callTimeout = 5 * time.Second

// call calls a method and waits for the answer. An error answer is a *busError.
func (b *busConn) call(destination string, path objectPath, iface, member, sig string, args ...any) (*message, error) {
	waiting := make(chan *message, 1)
	m := &message{kind: typeMethodCall, path: path, iface: iface, member: member, destination: destination, sig: sig, body: args}
	// The serial is known only once the message is written, so the pending entry is made
	// under the writing lock, before the answer can arrive.
	b.writing.Lock()
	m.serial = b.serial.Add(1)
	data, err := m.marshal()
	if err != nil {
		b.writing.Unlock()
		return nil, err
	}
	b.lock.Lock()
	select {
	case <-b.done:
		b.lock.Unlock()
		b.writing.Unlock()
		return nil, b.closedError()
	default:
	}
	b.pending[m.serial] = waiting
	b.lock.Unlock()
	_ = b.conn.SetWriteDeadline(time.Now().Add(callTimeout))
	_, err = b.conn.Write(data)
	b.writing.Unlock()
	if err != nil {
		b.forget(m.serial)
		return nil, err
	}
	timer := time.NewTimer(callTimeout)
	defer timer.Stop()
	select {
	case reply, ok := <-waiting:
		if !ok {
			return nil, b.closedError()
		}
		if reply.kind == typeError {
			text, _ := firstString(reply)
			return nil, &busError{name: reply.errorName, text: text}
		}
		return reply, nil
	case <-timer.C:
		b.forget(m.serial)
		return nil, fmt.Errorf("dbus: no answer to %s.%s", iface, member)
	}
}

func (b *busConn) forget(serial uint32) {
	b.lock.Lock()
	defer b.lock.Unlock()
	delete(b.pending, serial)
}

func (b *busConn) closedError() error {
	b.lock.Lock()
	defer b.lock.Unlock()
	if b.failure != nil && !errors.Is(b.failure, net.ErrClosed) {
		return fmt.Errorf("dbus: connection lost: %w", b.failure)
	}
	return errors.New("dbus: connection closed")
}

// reply answers a method call.
func (b *busConn) reply(call *message, sig string, args ...any) error {
	if call.flags&flagNoReplyExpected != 0 {
		return nil
	}
	_, err := b.send(&message{kind: typeMethodReturn, replySerial: call.serial, destination: call.sender, sig: sig, body: args})
	return err
}

// replyError answers a method call with an error.
func (b *busConn) replyError(call *message, name, text string) error {
	if call.flags&flagNoReplyExpected != 0 {
		return nil
	}
	_, err := b.send(&message{kind: typeError, replySerial: call.serial, destination: call.sender, errorName: name, sig: "s", body: []any{text}})
	return err
}

// emit sends a signal to everyone who listens for it.
func (b *busConn) emit(path objectPath, iface, member, sig string, args ...any) error {
	_, err := b.send(&message{kind: typeSignal, flags: flagNoReplyExpected, path: path, iface: iface, member: member, sig: sig, body: args})
	return err
}

// close ends the connection and waits until reading has stopped.
func (b *busConn) close() {
	b.conn.Close()
	<-b.done
}

// firstString is the first value of a message's body when it is a string.
func firstString(m *message) (string, bool) {
	if m == nil || len(m.body) == 0 {
		return "", false
	}
	text, ok := m.body[0].(string)
	return text, ok
}
