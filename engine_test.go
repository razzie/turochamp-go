package turochamp

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/malbrecht/chess"
)

func game(t *testing.T, fen string) *Game {
	t.Helper()
	g, err := NewGame(fen)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestPythonReference(t *testing.T) {
	data, err := os.ReadFile("testdata/reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures []struct {
		Name, FEN, Move         string
		MaxPlies, QPlies, PSTab int
		Material                float64
		Positional              []float64
	}
	if err = json.Unmarshal(data, &fixtures); err != nil {
		t.Fatal(err)
	}
	for _, f := range fixtures {
		t.Run(f.Name, func(t *testing.T) {
			g := game(t, f.FEN)
			if got := Material(g.Board()); got != f.Material {
				t.Errorf("material %v, want %v", got, f.Material)
			}
			for i, want := range f.Positional {
				color := g.Board().SideToMove ^ i
				if got := Positional(g.Board(), color, float64(f.PSTab)); math.Abs(got-want) > 1e-9 {
					t.Errorf("positional color %d: %v, want %v", color, got, want)
				}
			}
			o := DefaultOptions()
			o.MaxPlies, o.QPlies, o.PSTWeight = f.MaxPlies, f.QPlies, float64(f.PSTab)
			result := Search(context.Background(), g, o)
			if got := UCI(g.Board(), result.Move, false); got != f.Move {
				t.Errorf("move %s, want %s; candidates %+v", got, f.Move, result.Candidates)
			}
			if g.Board().Fen() != f.FEN {
				t.Error("search changed board")
			}
			if !result.Complete {
				t.Error("search did not complete")
			}
		})
	}
}

func perft(b *chess.Board, depth int) int {
	if depth == 0 {
		return 1
	}
	n := 0
	for _, m := range b.LegalMoves() {
		n += perft(b.MakeMove(m), depth-1)
	}
	return n
}

func TestLegalMoves(t *testing.T) {
	for _, test := range []struct {
		fen         string
		depth, want int
	}{
		{"", 3, 8902},
		{"r3k2r/p1ppqpb1/bn2pnp1/3PN3/1p2P3/2N2Q1p/PPPBBPPP/R3K2R w KQkq - 0 1", 3, 97862},
		{"8/2p5/3p4/KP5r/1R3p1k/8/4P1P1/8 w - - 0 1", 3, 2812},
	} {
		g := game(t, test.fen)
		if got := perft(g.Board(), test.depth); got != test.want {
			t.Errorf("perft %q: %d, want %d", test.fen, got, test.want)
		}
	}
}

func TestSpecialMoves(t *testing.T) {
	for _, test := range []struct {
		fen, move string
		square    chess.Sq
		piece     chess.Piece
	}{
		{"r3k2r/8/8/8/8/8/8/R3K2R w KQkq - 0 1", "e1g1", chess.F1, chess.WR},
		{"4k3/8/8/3pP3/8/8/8/4K3 w - d6 0 1", "e5d6", chess.D5, chess.NoPiece},
		{"7k/1P6/8/8/8/8/2K5/8 w - - 0 1", "b7b8n", chess.B8, chess.WN},
		{"4k3/8/8/8/8/8/8/1R1K2R1 w GB - 0 1", "d1g1", chess.F1, chess.WR},
	} {
		g := game(t, test.fen)
		before := g.Board().Fen()
		if err := g.Push(test.move); err != nil {
			t.Fatal(err)
		}
		if g.Board().Piece[test.square] != test.piece {
			t.Errorf("after %s: %s", test.move, g.Board().Fen())
		}
		if err := g.Undo(); err != nil {
			t.Fatal(err)
		}
		if g.Board().Fen() != before {
			t.Error("undo changed position")
		}
	}
}

func TestDrawsAndTerminal(t *testing.T) {
	for _, fen := range []string{
		"7k/5Q2/6K1/8/8/8/8/8 b - - 0 1",
		"7k/6Q1/6K1/8/8/8/8/8 b - - 0 1",
		"7k/8/6K1/8/8/8/8/8 w - - 0 1",
		"7k/8/6K1/8/8/8/8/R7 w - - 100 1",
	} {
		g := game(t, fen)
		if g.Outcome() == "*" {
			t.Errorf("not terminal: %s", fen)
		}
		if result := Search(context.Background(), g, DefaultOptions()); result.Move != chess.NullMove {
			t.Errorf("terminal move: %v", result.Move)
		}
	}
	g := game(t, "")
	for _, m := range strings.Fields("g1f3 g8f6 f3g1 f6g8 g1f3 g8f6 f3g1") {
		if err := g.Push(m); err != nil {
			t.Fatal(err)
		}
	}
	if g.Outcome() != "1/2-1/2" {
		t.Error("missing repetition claim by next move")
	}
}

func TestSearchLimits(t *testing.T) {
	g := game(t, "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	o := DefaultOptions()
	for _, test := range []struct {
		ctx   context.Context
		nodes uint64
	}{
		{ctx, 0}, {context.Background(), 1},
	} {
		o.Nodes = test.nodes
		r := Search(test.ctx, g, o)
		if r.Move == chess.NullMove || r.Complete {
			t.Errorf("missing interrupted fallback: %+v", r)
		}
		if test.nodes > 0 && r.Nodes > test.nodes {
			t.Errorf("node limit exceeded: %d", r.Nodes)
		}
	}
}

func TestEasyPlay(t *testing.T) {
	list := []Candidate{{Material: 2}, {Material: 1.5}, {Material: 0}, {Material: -1}}
	o := DefaultOptions()
	for _, color := range []int{chess.White, chess.Black} {
		if got := selectIndex(list, color, o); got != 0 {
			t.Errorf("default index %d", got)
		}
	}
	o.PlayerAdvantage = 10
	if got := selectIndex(list, chess.White, o); got != 3 {
		t.Errorf("advantage index %d", got)
	}
	o.PlayerAdvantage = 30
	if got := selectIndex(list, chess.White, o); got != 2 {
		t.Errorf("draw fallback index %d", got)
	}
	o.PlayerAdvantage = 0
	o.BlunderPercent, o.BlunderError = 100, 6
	for i := 0; i < 100; i++ {
		if got := selectIndex(list, chess.White, o); got > 1 {
			t.Fatalf("blunder outside tolerance: %d", got)
		}
	}
	o.EasyLearn = 2
	for _, lambda := range []float64{2, 0, math.NaN(), math.SmallestNonzeroFloat64} {
		o.EasyLambda = lambda
		for i := 0; i < 20; i++ {
			if got := selectIndex(list, chess.White, o); got < 0 || got > 1 {
				t.Fatalf("learn outside range: %d", got)
			}
		}
	}
}

func TestRejectBadInput(t *testing.T) {
	for _, fen := range []string{"x", "8/8/8/8/8/8/8/8 w - - 0 1", "9/8/8/8/8/8/4k3/4K3 w - - 0 1",
		"7k/8/8/8/8/8/8/K7 w ? - 0 1", "7k/8/8/8/8/8/8/K7 w - e9 0 1",
		"7k/8/8/8/8/8/8/K7 w - - -1 1"} {
		if _, err := NewGame(fen); err == nil {
			t.Errorf("accepted FEN %q", fen)
		}
	}
	g := game(t, "")
	for _, move := range []string{"--", "e2e5", "bad", ""} {
		if err := g.Push(move); err == nil {
			t.Errorf("accepted move %q", move)
		}
	}
}
