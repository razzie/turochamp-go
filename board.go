package turochamp

import (
	"fmt"
	"math/bits"
	"strconv"
	"strings"

	"github.com/malbrecht/chess"
)

// Game keeps the history needed for repetition claims. An empty FEN starts a
// standard game. Board values must not be changed while a search is running.
type Game struct {
	history []*chess.Board
}

func NewGame(fen string) (*Game, error) {
	if fen == "" {
		fen = "rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1"
	}
	fields := strings.Fields(fen)
	if len(fields) != 6 {
		return nil, fmt.Errorf("FEN needs six fields")
	}
	ranks := strings.Split(fields[0], "/")
	if len(ranks) != 8 {
		return nil, fmt.Errorf("FEN needs eight ranks")
	}
	for _, rank := range ranks {
		n := 0
		for _, c := range rank {
			switch {
			case c >= '1' && c <= '8':
				n += int(c - '0')
			case strings.ContainsRune("pnbrqkPNBRQK", c):
				n++
			default:
				return nil, fmt.Errorf("invalid FEN piece")
			}
		}
		if n != 8 {
			return nil, fmt.Errorf("FEN rank needs eight squares")
		}
	}
	if fields[2] != "-" {
		seen := map[rune]bool{}
		for _, c := range fields[2] {
			if !strings.ContainsRune("KQkqABCDEFGHabcdefgh", c) || seen[c] {
				return nil, fmt.Errorf("invalid castling rights")
			}
			seen[c] = true
		}
	}
	half, err := strconv.Atoi(fields[4])
	if err != nil || half < 0 {
		return nil, fmt.Errorf("invalid halfmove counter")
	}
	full, err := strconv.Atoi(fields[5])
	if err != nil || full < 1 {
		return nil, fmt.Errorf("invalid fullmove counter")
	}
	b, err := chess.ParseFen(fen)
	if err != nil {
		return nil, err
	}
	kings := [2]int{}
	for sq, p := range b.Piece {
		if p.Type() == chess.King {
			kings[p.Color()]++
		}
		if p.Type() == chess.Pawn && (sq < 8 || sq >= 56) {
			return nil, fmt.Errorf("pawn on promotion rank")
		}
	}
	if kings != [2]int{1, 1} {
		return nil, fmt.Errorf("FEN needs one king of each color")
	}
	if inCheck(b, b.SideToMove^1) {
		return nil, fmt.Errorf("side that just moved is in check")
	}
	if b.EpSquare != chess.NoSquare {
		rank := 5
		step := -8
		if b.SideToMove == chess.Black {
			rank, step = 2, 8
		}
		if b.EpSquare.Rank() != rank || b.Piece[b.EpSquare] != chess.NoPiece ||
			b.Piece[int(b.EpSquare)+step] != chess.Piece(chess.Pawn|(b.SideToMove^1)) {
			return nil, fmt.Errorf("invalid en passant target")
		}
	}
	return &Game{history: []*chess.Board{b}}, nil
}

func (g *Game) Board() *chess.Board { return g.history[len(g.history)-1] }

// Push accepts SAN or coordinate notation and rejects illegal and null moves.
func (g *Game) Push(text string) error {
	m, err := g.Board().ParseMove(text)
	if err != nil || m == chess.NullMove {
		return fmt.Errorf("illegal move: %s", text)
	}
	g.history = append(g.history, g.Board().MakeMove(m))
	return nil
}

func (g *Game) Undo() error {
	if len(g.history) < 2 {
		return fmt.Errorf("no move to undo")
	}
	g.history = g.history[:len(g.history)-1]
	return nil
}

// Outcome returns "*", "1-0", "0-1", or "1/2-1/2". Claimable draws are
// treated as draws, as in PyTuroChamp's getmove().
func (g *Game) Outcome() string {
	b := g.Board()
	if value, ended := terminal(b, legalMoves(b), g.history, true); ended {
		if value > 0 {
			return "1-0"
		}
		if value < 0 {
			return "0-1"
		}
		return "1/2-1/2"
	}
	return "*"
}

func isCastle(b *chess.Board, m chess.Move) bool {
	return b.Piece[m.From].Type() == chess.King &&
		b.Piece[m.To] == chess.Piece(chess.Rook|b.SideToMove)
}

func isCapture(b *chess.Board, m chess.Move) bool {
	return !isCastle(b, m) && (b.Piece[m.To] != chess.NoPiece ||
		(b.Piece[m.From].Type() == chess.Pawn && m.From.File() != m.To.File()))
}

// UCI formats castling according to the negotiated UCI_Chess960 setting.
func UCI(b *chess.Board, m chess.Move, chess960 bool) string {
	if !chess960 && m != chess.NullMove && isCastle(b, m) {
		if m.To < m.From {
			m.To = chess.Square(2, m.From.Rank())
		} else {
			m.To = chess.Square(6, m.From.Rank())
		}
	}
	return m.Uci(b)
}

// attacks includes friendly blockers and attacks by pinned pieces.
func attacks(b *chess.Board, from chess.Sq, kind int) uint64 {
	p := b.Piece[from]
	var result uint64
	directions := [][2]int{}
	switch kind {
	case chess.Pawn:
		dy := 1
		if p.Color() == chess.Black {
			dy = -1
		}
		directions = [][2]int{{-1, dy}, {1, dy}}
	case chess.Knight:
		directions = [][2]int{{-2, -1}, {-2, 1}, {-1, -2}, {-1, 2}, {1, -2}, {1, 2}, {2, -1}, {2, 1}}
	case chess.Bishop:
		directions = [][2]int{{-1, -1}, {-1, 1}, {1, -1}, {1, 1}}
	case chess.Rook:
		directions = [][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}}
	case chess.King, chess.Queen:
		directions = [][2]int{{-1, -1}, {-1, 0}, {-1, 1}, {0, -1}, {0, 1}, {1, -1}, {1, 0}, {1, 1}}
	}
	slider := kind == chess.Bishop || kind == chess.Rook || kind == chess.Queen
	for _, d := range directions {
		for x, y := from.File()+d[0], from.Rank()+d[1]; x >= 0 && x < 8 && y >= 0 && y < 8; x, y = x+d[0], y+d[1] {
			sq := chess.Square(x, y)
			result |= uint64(1) << sq
			if !slider || b.Piece[sq] != chess.NoPiece {
				break
			}
		}
	}
	return result
}

func attackers(b *chess.Board, color int, to chess.Sq) uint64 {
	var result uint64
	for i, p := range b.Piece {
		if p != chess.NoPiece && p.Color() == color &&
			attacks(b, chess.Sq(i), p.Type())&(uint64(1)<<to) != 0 {
			result |= uint64(1) << i
		}
	}
	return result
}

func inCheck(b *chess.Board, color int) bool {
	for i, p := range b.Piece {
		if p == chess.Piece(chess.King|color) {
			return attackers(b, color^1, chess.Sq(i)) != 0
		}
	}
	return false
}

func insufficient(b *chess.Board) bool {
	var minors, knights, squareColors int
	for sq, p := range b.Piece {
		switch p.Type() {
		case chess.Pawn, chess.Rook, chess.Queen:
			return false
		case chess.Knight:
			minors++
			knights++
		case chess.Bishop:
			minors++
			squareColors |= 1 << ((sq/8 + sq%8) % 2)
		}
	}
	return minors <= 1 || (knights == 0 && bits.OnesCount(uint(squareColors)) <= 1)
}

type positionKey struct {
	pieces [64]chess.Piece
	turn   int
	castle [4]chess.Sq
	ep     chess.Sq
}

func key(b *chess.Board) positionKey {
	k := positionKey{b.Piece, b.SideToMove, b.CastleSq, chess.NoSquare}
	if b.EpSquare != chess.NoSquare {
		for _, m := range b.LegalMoves() {
			if m.To == b.EpSquare && b.Piece[m.From].Type() == chess.Pawn &&
				m.From.File() != m.To.File() {
				k.ep = b.EpSquare
				break
			}
		}
	}
	return k
}

func repetitions(b *chess.Board, history []*chess.Board) int {
	k, n := key(b), 0
	for i := len(history) - 1; i >= 0 && i >= len(history)-1-b.Rule50; i-- {
		if key(history[i]) == k {
			n++
		}
	}
	return n
}

func terminal(b *chess.Board, moves []chess.Move, history []*chess.Board, claim bool) (float64, bool) {
	if len(moves) == 0 {
		if inCheck(b, b.SideToMove) {
			if b.SideToMove == chess.White {
				return -1000, true
			}
			return 1000, true
		}
		return 0, true
	}
	if insufficient(b) || b.Rule50 >= 100 || repetitions(b, history) >= 3 {
		return 0, true
	}
	// A draw may also be claimed by announcing the next move.
	if claim && (b.Rule50 >= 99 || len(history) >= 7) {
		counts := make(map[positionKey]int)
		for _, old := range history {
			counts[key(old)]++
		}
		for _, m := range moves {
			next := b.MakeMove(m)
			if counts[key(next)] >= 2 ||
				(next.Rule50 >= 100 && len(next.LegalMoves()) > 0) {
				return 0, true
			}
		}
	}
	return 0, false
}
