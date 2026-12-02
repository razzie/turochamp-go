package protocol

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/malbrecht/chess"
	tc "github.com/razzie/turochamp-go"
)

// Console plays White against TUROCHAMP as Black.
func Console(in io.Reader, out io.Writer) error {
	g, _ := tc.NewGame("")
	scanner := bufio.NewScanner(in)
	for {
		b := g.Board()
		for rank := 7; rank >= 0; rank-- {
			fmt.Fprintf(out, "%d ", rank+1)
			for file := 0; file < 8; file++ {
				fmt.Fprintf(out, "%c ", chess.PieceLetters[b.Piece[chess.Square(file, rank)]])
			}
			fmt.Fprintln(out)
		}
		fmt.Fprintln(out, "  a b c d e f g h")
		if result := g.Outcome(); result != "*" {
			fmt.Fprintln(out, "Game result:", result)
			return nil
		}
		fmt.Fprint(out, "Your move (SAN or coordinates; quit to exit)? ")
		if !scanner.Scan() {
			return scanner.Err()
		}
		move := strings.TrimSpace(scanner.Text())
		if move == "quit" {
			return nil
		}
		if err := g.Push(move); err != nil {
			fmt.Fprintln(out, err)
			continue
		}
		if result := g.Outcome(); result != "*" {
			fmt.Fprintln(out, "Game result:", result)
			return nil
		}
		r := tc.Search(context.Background(), g, tc.DefaultOptions())
		fmt.Fprintf(out, "My move: %s (%s)\n", tc.UCI(g.Board(), r.Move, false), r.Move.San(g.Board()))
		if err := g.Push(tc.UCI(g.Board(), r.Move, true)); err != nil {
			return err
		}
	}
}
