package tray

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"io"
	"net"
	"reflect"
	"strings"
	"testing"
)

func TestSplitTypes(t *testing.T) {
	cases := map[string][]string{
		"":             nil,
		"s":            {"s"},
		"su":           {"s", "u"},
		"a{sv}":        {"a{sv}"},
		"u(ia{sv}av)":  {"u", "(ia{sv}av)"},
		"aiai":         {"ai", "ai"},
		"a(iiay)s":     {"a(iiay)", "s"},
		"(sa(iiay)ss)": {"(sa(iiay)ss)"},
	}
	for sig, want := range cases {
		got, err := splitTypes(sig)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("splitTypes(%q) = %q, %v; want %q", sig, got, err, want)
		}
	}
	for _, bad := range []string{"a", "(", "()", "(s", "{sv}x", "a{s}", "a{vs}x", "z", "{ss"} {
		if _, err := splitTypes(bad); err == nil {
			t.Errorf("splitTypes(%q) accepted a bad signature", bad)
		}
	}
}

// The bytes of a small dictionary, worked out by hand from the specification: the array's
// length, padding to 8 for the entry, the key, the variant's signature and its value aligned to 4.
func TestEncodeDictionaryBytes(t *testing.T) {
	var e encoder
	if err := e.value("a{sv}", []dictEntry{{"a", variant{sig: "u", value: uint32(7)}}}); err != nil {
		t.Fatal(err)
	}
	want, _ := hex.DecodeString("10000000" + "00000000" + "01000000" + "6100" + "017500" + "000000" + "07000000")
	if !bytes.Equal(e.buf, want) {
		t.Fatalf("got  %x\nwant %x", e.buf, want)
	}
}

func TestEncodeEmptyArrayStillAligns(t *testing.T) {
	// An empty array of structs still pads to 8 after its length, and the padding is not counted.
	var e encoder
	if err := e.values("ya(ii)y", []any{byte(1), []any{}, byte(2)}); err != nil {
		t.Fatal(err)
	}
	want, _ := hex.DecodeString("01000000" + "00000000" + "02")
	if !bytes.Equal(e.buf, want) {
		t.Fatalf("got  %x\nwant %x", e.buf, want)
	}
}

func TestMessageRoundTrip(t *testing.T) {
	layout := []any{int32(0), []dictEntry{{"children-display", variant{sig: "s", value: "submenu"}}}, []any{
		variant{sig: "(ia{sv}av)", value: []any{int32(5), []dictEntry{{"label", variant{sig: "s", value: "Open Troy"}}, {"enabled", variant{sig: "b", value: false}}}, []any{}}},
	}}
	sent := &message{
		kind: typeMethodReturn, serial: 9, replySerial: 4, destination: ":1.7", sig: "u(ia{sv}av)ayvxdgo",
		body: []any{uint32(3), layout, []byte{1, 2, 3}, variant{sig: "as", value: []string{"x", "y"}}, int64(-5), 1.5, signature("a{sv}"), objectPath("/MenuBar")},
	}
	data, err := sent.marshal()
	if err != nil {
		t.Fatal(err)
	}
	if data[0] != 'l' || data[1] != typeMethodReturn || data[3] != 1 {
		t.Fatalf("bad header: %x", data[:4])
	}
	got, err := readMessage(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if got.kind != typeMethodReturn || got.serial != 9 || got.replySerial != 4 || got.destination != ":1.7" || got.sig != sent.sig {
		t.Fatalf("header came back as %+v", got)
	}
	wantBody := []any{
		uint32(3),
		[]any{int32(0), []any{dictEntry{"children-display", variant{"s", "submenu"}}}, []any{
			variant{sig: "(ia{sv}av)", value: []any{int32(5), []any{dictEntry{"label", variant{"s", "Open Troy"}}, dictEntry{"enabled", variant{"b", false}}}, []any{}}},
		}},
		[]byte{1, 2, 3},
		variant{sig: "as", value: []any{"x", "y"}},
		int64(-5),
		1.5,
		signature("a{sv}"),
		objectPath("/MenuBar"),
	}
	if !reflect.DeepEqual(got.body, wantBody) {
		t.Fatalf("body came back as\n%#v\nwant\n%#v", got.body, wantBody)
	}
}

func TestReadBigEndianMessage(t *testing.T) {
	// A signal as a big-endian sender writes it: member "X", signature "u", body 258. The
	// fields array (23 bytes) holds MEMBER from offset 16 and, aligned to 8, SIGNATURE from 32;
	// the body starts at the next multiple of 8.
	data, _ := hex.DecodeString(
		"42040101" + "00000004" + "00000002" + "00000017" +
			"03017300" + "00000001" + "5800" + "000000000000" +
			"08016700" + "017500" + "00" +
			"00000102")
	got, err := readMessage(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if got.kind != typeSignal || got.serial != 2 || got.member != "X" || got.sig != "u" || len(got.body) != 1 || got.body[0] != uint32(258) {
		t.Fatalf("got %+v", got)
	}
}

func TestRefusesBadValues(t *testing.T) {
	cases := []struct {
		sig   string
		value any
	}{
		{"u", "text"},
		{"y", 300},
		{"i", int64(1) << 40},
		{"s", "a\x00b"},
		{"(ii)", []any{int32(1)}},
		{"v", variant{sig: "ss", value: "x"}},
		{"ay", []any{"x"}},
	}
	for _, c := range cases {
		var e encoder
		if err := e.value(c.sig, c.value); err == nil {
			t.Errorf("value(%q, %#v) was accepted", c.sig, c.value)
		}
	}
	// A message that claims more than the specification allows is refused before it is read.
	huge := []byte{'l', 1, 0, 1, 0xff, 0xff, 0xff, 0x7f, 1, 0, 0, 0, 0, 0, 0, 0}
	if _, err := readMessage(bytes.NewReader(huge)); err == nil {
		t.Error("a message of 2 GB was accepted")
	}
	// A truncated body is an error, not a panic.
	good, _ := (&message{kind: typeSignal, path: "/a", iface: "a.b", member: "C", sig: "s", body: []any{"hello"}}).marshal()
	for cut := 1; cut < len(good); cut++ {
		_, _ = readMessage(bytes.NewReader(good[:cut]))
	}
}

func TestSessionBusAddresses(t *testing.T) {
	env := func(values map[string]string) func(string) string {
		return func(name string) string { return values[name] }
	}
	cases := []struct {
		values map[string]string
		want   []string
	}{
		{map[string]string{"DBUS_SESSION_BUS_ADDRESS": "unix:path=/run/user/1000/bus"}, []string{"/run/user/1000/bus"}},
		{map[string]string{"DBUS_SESSION_BUS_ADDRESS": "unix:abstract=/tmp/dbus-XYZ,guid=abc"}, []string{"@/tmp/dbus-XYZ"}},
		{map[string]string{"DBUS_SESSION_BUS_ADDRESS": "tcp:host=x,port=1;unix:path=/tmp/a%20b"}, []string{"/tmp/a b"}},
		{map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000/"}, []string{"/run/user/1000/bus"}},
		{map[string]string{}, []string{"/run/user/1000/bus"}},
	}
	for _, c := range cases {
		got := sessionBusAddresses(env(c.values), 1000)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v: got %q, want %q", c.values, got, c.want)
		}
	}
}

// A bus played by the test over a pipe: it checks the authentication and answers Hello.
func TestStartBusAuthenticatesAndSaysHello(t *testing.T) {
	client, server := net.Pipe()
	defer server.Close()
	failed := make(chan string, 1)
	go func() {
		reader := bufio.NewReader(server)
		line, err := reader.ReadString('\n')
		if err != nil || line != "\x00AUTH EXTERNAL 31303030\r\n" {
			failed <- "auth line " + strings.TrimSpace(line)
			return
		}
		io.WriteString(server, "OK 0123456789abcdef\r\n")
		line, err = reader.ReadString('\n')
		if err != nil || line != "BEGIN\r\n" {
			failed <- "begin line " + line
			return
		}
		hello, err := readMessage(reader)
		if err != nil || hello.member != "Hello" || hello.destination != busName || hello.path != busPath {
			failed <- "hello message"
			return
		}
		reply, _ := (&message{kind: typeMethodReturn, serial: 1, replySerial: hello.serial, sig: "s", body: []any{":1.42"}}).marshal()
		server.Write(reply)
		failed <- ""
	}()
	bus, err := startBus(client, 1000)
	if err != nil {
		t.Fatal(err)
	}
	defer bus.close()
	if problem := <-failed; problem != "" {
		t.Fatal(problem)
	}
	if bus.name != ":1.42" {
		t.Fatalf("name %q", bus.name)
	}
}

func TestStartBusRefused(t *testing.T) {
	client, server := net.Pipe()
	defer server.Close()
	go func() {
		bufio.NewReader(server).ReadString('\n')
		io.WriteString(server, "REJECTED EXTERNAL\r\n")
	}()
	if _, err := startBus(client, 1000); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("got %v", err)
	}
}
