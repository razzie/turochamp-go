package protocol

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/malbrecht/chess"
	tc "github.com/razzie/turochamp-go"
)

type client struct {
	in    *io.PipeWriter
	lines chan string
}

func connect(t *testing.T) *client {
	t.Helper()
	input, writer := io.Pipe()
	output, reader := io.Pipe()
	c := &client{writer, make(chan string, 256)}
	done := make(chan error, 1)
	go func() { done <- Run(input, reader); reader.Close() }()
	go func() {
		scanner := bufio.NewScanner(output)
		for scanner.Scan() {
			c.lines <- scanner.Text()
		}
		close(c.lines)
	}()
	t.Cleanup(func() {
		writer.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("protocol did not exit")
		}
		output.Close()
	})
	return c
}

func (c *client) send(t *testing.T, line string) {
	t.Helper()
	if _, err := fmt.Fprintln(c.in, line); err != nil {
		t.Fatal(err)
	}
}

func (c *client) until(t *testing.T, prefix string) string {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case line, ok := <-c.lines:
			if !ok {
				t.Fatalf("output closed before %q", prefix)
			}
			if strings.HasPrefix(line, prefix) {
				return line
			}
		case <-timer.C:
			t.Fatalf("timed out waiting for %q", prefix)
		}
	}
}

func TestUCI(t *testing.T) {
	c := connect(t)
	c.send(t, "uci")
	c.until(t, "uciok")
	c.send(t, "isready")
	c.until(t, "readyok")
	c.send(t, "position startpos moves e2e4")
	c.send(t, "go")
	best := strings.TrimPrefix(c.until(t, "bestmove "), "bestmove ")
	g, _ := tc.NewGame("")
	g.Push("e2e4")
	if err := g.Push(best); err != nil {
		t.Fatal(err)
	}
	// UCI position commands replace the board and do not append the engine move.
	c.send(t, "position startpos")
	c.send(t, "go nodes 1")
	best = strings.TrimPrefix(c.until(t, "bestmove "), "bestmove ")
	g, _ = tc.NewGame("")
	if err := g.Push(best); err != nil {
		t.Fatal(err)
	}
	c.send(t, "position fen 7k/6Q1/6K1/8/8/8/8/8 b - - 0 1")
	c.send(t, "go")
	if got := c.until(t, "bestmove "); got != "bestmove 0000" {
		t.Error(got)
	}
}

func TestUCIStopAndReady(t *testing.T) {
	c := connect(t)
	c.send(t, "uci")
	c.until(t, "uciok")
	c.send(t, "setoption name maxplies value 10")
	c.send(t, "go infinite")
	c.send(t, "isready")
	c.until(t, "readyok")
	c.send(t, "stop")
	c.until(t, "bestmove ")
	c.send(t, "go movetime 20")
	c.until(t, "bestmove ")
	c.send(t, "quit")
}

func TestUCIErrorsRecover(t *testing.T) {
	c := connect(t)
	c.send(t, "uci")
	c.until(t, "uciok")
	for _, bad := range []string{
		"position", "position fen bad", "position startpos moves e2e5",
		"setoption name maxplies value -1", "setoption name matetest value perhaps",
		"go depth 0", "go nodes no", "go movetime", "go wtime -1",
	} {
		c.send(t, bad)
		c.until(t, "info string ")
	}
	c.send(t, "isready")
	c.until(t, "readyok")
	c.send(t, "go nodes 1")
	c.until(t, "bestmove ")
}

func TestXBoard(t *testing.T) {
	c := connect(t)
	c.send(t, "xboard")
	c.send(t, "protover 2")
	c.until(t, "feature ")
	c.send(t, "new")
	c.send(t, "force")
	c.send(t, "usermove e2e4")
	c.send(t, "ping 17")
	c.until(t, "pong 17")
	c.send(t, "go")
	move := strings.TrimPrefix(c.until(t, "move "), "move ")
	g, _ := tc.NewGame("")
	g.Push("e2e4")
	if err := g.Push(move); err != nil {
		t.Fatal(err)
	}
	c.send(t, "force")
	c.send(t, "undo")
	c.send(t, "setboard 7k/6Q1/6K1/8/8/8/8/8 b - - 0 1")
	c.send(t, "go")
	c.until(t, "1-0 ")
}

func TestPositionAndChess960(t *testing.T) {
	g, err := position(strings.Fields("fen 4k3/8/8/8/8/8/8/1R1K2R1 w GB - 0 1 moves d1g1"), true)
	if err != nil {
		t.Fatal(err)
	}
	if g.Board().Piece[chess.G1] != chess.WK || g.Board().Piece[chess.F1] != chess.WR {
		t.Error(g.Board().Fen())
	}
	for _, test := range []struct {
		text string
		mode bool
		want string
	}{
		{"fen r3k2r/8/8/8/8/8/8/R3K2R w KQkq - 0 1 moves e1g1", false, "R4RK1"},
		{"fen r3k2r/8/8/8/8/8/8/R3K2R w KQkq - 0 1 moves e1h1", true, "R4RK1"},
	} {
		g, err := position(strings.Fields(test.text), test.mode)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(g.Board().Fen(), test.want) {
			t.Error(g.Board().Fen())
		}
	}
	if _, err := position(strings.Fields("startpos moves e4"), false); err == nil {
		t.Error("accepted SAN in UCI")
	}
}

func TestOptions(t *testing.T) {
	g, _ := tc.NewGame("")
	s := &session{game: g, options: tc.DefaultOptions()}
	for _, o := range spinOptions {
		if err := s.setOption(strings.Fields(fmt.Sprintf("name %s value %d", o.name, o.value))); err != nil {
			t.Fatal(err)
		}
	}
	if s.options != tc.DefaultOptions() {
		t.Errorf("wrong defaults: %+v", s.options)
	}
	if err := s.setOption(strings.Fields("name UCI_Chess960 value true")); err != nil || !s.chess960 {
		t.Fatal(err)
	}
	o, budget, hold, err := s.limits(strings.Fields("depth 3 nodes 99 wtime 30000 winc 1000 movestogo 20"))
	if err != nil || o.MaxPlies != 2 || o.Nodes != 99 || budget != 2*time.Second || hold {
		t.Errorf("%+v %v %v %v", o, budget, hold, err)
	}
}

func TestConsole(t *testing.T) {
	var out bytes.Buffer
	if err := Console(strings.NewReader("bad\ne4\nquit\n"), &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"illegal move", "My move:", "Your move"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
}
