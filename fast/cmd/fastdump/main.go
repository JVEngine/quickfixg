// Command fastdump decodes FAST messages from hex lines using a template file.
//
//	fastdump -t templates.xml [-lenient] [file]
//
// Each input line is one message as hex, optionally prefixed by a channel
// label and a space ("1 7fe0..."); each channel has its own decoder state.
// With no file, input is read from standard input.
package main

import (
	"bufio"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/JVEngine/quickfixg/fast"
)

func main() {
	tfile := flag.String("t", "", "template XML file (required)")
	lenient := flag.Bool("lenient", false, "treat missing copy state as null (mid-stream captures)")
	flag.Parse()
	if *tfile == "" {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*tfile, *lenient, flag.Arg(0), os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "fastdump:", err)
		os.Exit(1)
	}
}

func run(tfile string, lenient bool, input string, stdin io.Reader, out io.Writer) error {
	tf, err := os.Open(tfile)
	if err != nil {
		return err
	}
	tpls, err := fast.ParseTemplates(tf)
	tf.Close()
	if err != nil {
		return err
	}
	in := stdin
	if input != "" {
		f, err := os.Open(input)
		if err != nil {
			return err
		}
		defer f.Close()
		in = f
	}

	decs := map[string]*fast.Decoder{}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	failed := 0
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		ch, hx := "-", line
		if i := strings.IndexByte(line, ' '); i >= 0 {
			ch, hx = line[:i], strings.TrimSpace(line[i+1:])
		}
		buf, err := hex.DecodeString(hx)
		if err != nil {
			return fmt.Errorf("line %d: %w", n, err)
		}
		d := decs[ch]
		if d == nil {
			d = fast.NewDecoder(tpls)
			d.Lenient = lenient
			decs[ch] = d
		}
		var msg fast.Message
		if _, err := d.Decode(buf, &msg); err != nil {
			failed++
			fmt.Fprintf(out, "%d ch=%s ERROR %v\n", n, ch, err)
			continue
		}
		fmt.Fprintf(out, "%d ch=%s %s(%d)", n, ch, msg.Template, msg.TemplateID)
		for _, v := range msg.Fields {
			fmt.Fprintf(out, " %s=%s", v.Name, format(v))
		}
		fmt.Fprintln(out)
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if failed > 0 {
		return fmt.Errorf("%d message(s) failed to decode", failed)
	}
	return nil
}

func format(v fast.Value) string {
	if v.Null {
		return "null"
	}
	switch v.Kind {
	case fast.Int32, fast.Int64:
		return fmt.Sprint(v.I)
	case fast.Uint32, fast.Uint64:
		return fmt.Sprint(v.U)
	case fast.ASCII, fast.Unicode:
		return fmt.Sprintf("%q", v.S)
	case fast.ByteVector:
		return hex.EncodeToString(v.B)
	case fast.Decimal:
		return fmt.Sprintf("%de%d", v.Mant, v.Exp)
	case fast.Group:
		return fmt.Sprintf("{%d fields}", len(v.Grp))
	case fast.Sequence:
		return fmt.Sprintf("[%d entries]", len(v.Seq))
	}
	return "?"
}
