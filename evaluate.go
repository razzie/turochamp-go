package turochamp

import (
	"math"
	"math/bits"

	"github.com/malbrecht/chess"
)

// Material returns White minus Black in pawns, using Turing's piece values.
func Material(b *chess.Board) float64 {
	values := [...]float64{0, 1, 3, 3.5, 5, 10, 0}
	var value float64
	for _, p := range b.Piece {
		v := values[p.Type()/2]
		if p.Color() == chess.Black {
			v = -v
		}
		value += v
	}
	return value
}

func mobility(b *chess.Board, from chess.Sq, kind int) float64 {
	n := 0
	for a := attacks(b, from, kind); a != 0; a &= a - 1 {
		p := b.Piece[bits.TrailingZeros64(a)]
		if p == chess.NoPiece {
			n++
		} else if p.Color() != b.Piece[from].Color() {
			n += 2
		}
	}
	return math.RoundToEven(math.Sqrt(float64(n))*10) / 10
}

// Positional implements getpos(): the selected side's positional score,
// positive for White and negative for Black. PSTWeight is normally zero.
func Positional(b *chess.Board, color int, pstWeight float64) float64 {
	var score float64
	check := inCheck(b, b.SideToMove)
	moves := legalMoves(b)
	if len(moves) == 0 && check {
		score = 1000
		if b.SideToMove == chess.White {
			score = -1000
		}
	}
	pawns := 0
	for _, p := range b.Piece {
		if p.Type() == chess.Pawn {
			pawns++
		}
	}
	// Python's piece_map visits squares from h8 down to a1.
	for i := 63; i >= 0; i-- {
		p, sq := b.Piece[i], chess.Sq(i)
		if p == chess.NoPiece || p.Color() != color {
			continue
		}
		kind := p.Type() / 2
		if p.Type() == chess.King && pawns <= 8 {
			kind = 8
		}
		index := i
		if color == chess.White {
			index ^= 56
		}
		score += pstWeight * float64(pieceSquare[kind][index]) / 100
		if p.Type() == chess.Pawn {
			score += 0.2 * float64(sq.RelativeRank(color)-1)
			for a := attackers(b, color, sq); a != 0; a &= a - 1 {
				if b.Piece[bits.TrailingZeros64(a)].Type() != chess.Pawn {
					score += 0.3
					break
				}
			}
		} else {
			score += mobility(b, sq, p.Type())
			if p.Type() != chess.King && p.Type() != chess.Queen {
				switch n := bits.OnesCount64(attackers(b, color, sq)); {
				case n == 1:
					score++
				case n > 1:
					score += 1.5
				}
			}
			if p.Type() == chess.King {
				score -= mobility(b, sq, chess.Queen)
			}
		}
	}
	if check {
		score += 0.5
	}
	for _, m := range moves {
		next := b.MakeMove(m)
		if inCheck(next, next.SideToMove) && len(next.LegalMoves()) == 0 {
			score++
		}
	}
	if color == chess.Black {
		return -score
	}
	return score
}
