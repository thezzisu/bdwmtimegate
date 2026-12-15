package termio

import (
	"bytes"
	"net"
	"testing"

	"github.com/thezzisu/bdwmtimegate/internal/codec"
)

func TestKeyReaderArrowsCtrlAndGB18030(t *testing.T) {
	enc := codec.EncodingUTF8
	in := bytes.NewBuffer(nil)
	in.WriteString("\x1b[A\x1b[B\x1b[5~\x10a")
	in.WriteString("北")
	kr := NewKeyReader(in, func() string { return enc })

	want := []Key{
		{Type: KeyUp},
		{Type: KeyDown},
		{Type: KeyPgUp},
		{Type: KeyCtrl, Rune: 'P'},
		{Type: KeyRune, Rune: 'a'},
		{Type: KeyRune, Rune: '北'},
	}
	for i, w := range want {
		got, err := kr.ReadKey()
		if err != nil {
			t.Fatalf("step %d: ReadKey err=%v", i, err)
		}
		if got != w {
			t.Fatalf("step %d: got %+v want %+v", i, got, w)
		}
	}

	// Test GB18030 input decoding.
	gbIn := bytes.NewBuffer(codec.EncodeOutput([]byte("未名"), codec.EncodingGB18030))
	krGB := NewKeyReader(gbIn, func() string { return codec.EncodingGB18030 })
	for _, r := range []rune{'未', '名'} {
		got, err := krGB.ReadKey()
		if err != nil || got.Type != KeyRune || got.Rune != r {
			t.Fatalf("GB18030 read got %+v err=%v want %q", got, err, r)
		}
	}
}

func TestTelnetConnNAWSAndIACStrip(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()

	var gotRows, gotCols int
	done := make(chan struct{})
	go func() {
		defer close(done)
		// Drain server negotiation bytes, then send NAWS 100x30 + "hi".
		buf := make([]byte, 32)
		_, _ = c2.Read(buf)
		_, _ = c2.Write([]byte{
			iac, will, optNAWS,
			iac, sb, optNAWS, 0, 100, 0, 30, iac, se,
			'h', 'i',
		})
	}()

	tc := NewTelnetConn(c1, func(rows, cols int) {
		gotRows, gotCols = rows, cols
	})
	out := make([]byte, 2)
	n, err := tc.Read(out)
	if err != nil || n != 2 || string(out) != "hi" {
		t.Fatalf("TelnetConn Read: n=%d out=%q err=%v", n, string(out), err)
	}
	<-done
	if gotRows != 30 || gotCols != 100 {
		t.Fatalf("NAWS got %dx%d want 30x100", gotRows, gotCols)
	}
}
