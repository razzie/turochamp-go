// Package turochamp implements the TUROCHAMP engine from mdoege/PyTuroChamp.
package turochamp

import (
	"context"
	"math"
	"math/rand"
	"sort"
	"time"

	"github.com/malbrecht/chess"
)

type Options struct {
	MaxPlies, QPlies                        int
	PSTWeight                               float64
	MateTest                                bool
	MoveError, BlunderError, BlunderPercent int
	EasyLearn                               int
	EasyLambda                              float64
	PlayerAdvantage                         int
	// Nodes limits material-search nodes; zero means unlimited.
	Nodes uint64
}

func DefaultOptions() Options {
	return Options{MaxPlies: 1, QPlies: 7, MateTest: true, EasyLambda: 2}
}

type Candidate struct {
	Move                 chess.Move
	Positional, Material float64
}

type Result struct {
	Move chess.Move
	// Score is the selected material score in centipawns, for the side to move.
	Score   int
	Nodes   uint64
	Elapsed time.Duration
	// Candidates are ordered from best to worst; an interrupted root move is omitted.
	Candidates []Candidate
	Complete   bool
}

type search struct {
	ctx     context.Context
	options Options
	nodes   uint64
	history []*chess.Board
	stopped bool
}

func (s *search) cancelled() bool {
	if s.ctx.Err() != nil || (s.options.Nodes > 0 && s.nodes >= s.options.Nodes) {
		s.stopped = true
	}
	return s.stopped
}

// Search leaves the game unchanged. Cancellation returns the best completed
// root move, or a legal fallback if no root move finished.
func Search(ctx context.Context, g *Game, options Options) Result {
	start := time.Now()
	s := search{ctx: ctx, options: options, history: append([]*chess.Board(nil), g.history...)}
	b := g.Board()
	moves := legalMoves(b)
	result := Result{Complete: true}
	if value, ended := terminal(b, moves, s.history, true); ended {
		result.Score = int(100 * value)
		if b.SideToMove == chess.Black {
			result.Score = -result.Score
		}
		result.Elapsed = time.Since(start)
		return result
	}
	result.Move = moves[0]
	color := b.SideToMove
	sign := 1.0
	if color == chess.Black {
		sign = -1
	}
	last := Positional(b, color, options.PSTWeight)
	castleRights := canCastleLater(b, color)
	for _, m := range moves {
		if s.cancelled() {
			break
		}
		next := b.MakeMove(m)
		p := Positional(next, color, options.PSTWeight) - last
		if isCastle(b, m) {
			p += sign
		}
		if castleRights && canCastleLater(next, color) {
			p += sign
		}
		for _, reply := range legalMoves(next) {
			if isCastle(next, reply) {
				p += sign
			}
		}
		s.history = append(s.history, next)
		value, ended := terminal(next, legalMoves(next), s.history, true)
		if !ended {
			value = s.visit(next, b, m, 0, -1e6, 1e6)
		}
		s.history = s.history[:len(s.history)-1]
		if s.stopped {
			break
		}
		result.Candidates = append(result.Candidates, Candidate{m, p, value})
	}
	// The Python implementation reverses the stable ascending list for White.
	sort.SliceStable(result.Candidates, func(i, j int) bool {
		a, b := result.Candidates[i], result.Candidates[j]
		return a.Positional+1000*a.Material < b.Positional+1000*b.Material
	})
	if color == chess.White {
		for i, j := 0, len(result.Candidates)-1; i < j; i, j = i+1, j-1 {
			result.Candidates[i], result.Candidates[j] = result.Candidates[j], result.Candidates[i]
		}
	}
	if len(result.Candidates) > 0 {
		pick := selectIndex(result.Candidates, color, options)
		result.Move = result.Candidates[pick].Move
		result.Score = int(100 * sign * result.Candidates[pick].Material)
	}
	result.Nodes, result.Complete, result.Elapsed = s.nodes, !s.stopped, time.Since(start)
	return result
}

func canCastleLater(b *chess.Board, color int) bool {
	return b.CastleSq[color] != chess.NoSquare || b.CastleSq[color|2] != chess.NoSquare
}

func (s *search) visit(b, previous *chess.Board, last chess.Move, ply int, alpha, beta float64) float64 {
	if s.cancelled() {
		return Material(b)
	}
	s.nodes++
	moves := legalMoves(b)
	// Detect terminal nodes at every depth, including quiet checkmates.
	if len(moves) == 0 || (s.options.MateTest && ply < 2 && inCheck(b, b.SideToMove)) {
		if value, ended := terminal(b, moves, s.history, true); ended {
			return value
		}
	}
	if ply >= s.options.MaxPlies {
		dead := ply >= s.options.QPlies || len(moves) == 0
		if !dead && !inCheck(b, b.SideToMove) {
			dead = !(isCapture(previous, last) &&
				attackers(previous, previous.SideToMove^1, last.To) != 0) &&
				!inCheck(previous, previous.SideToMove)
		}
		if dead {
			return Material(b)
		}
		captures := moves[:0]
		for _, m := range moves {
			if isCapture(b, m) {
				captures = append(captures, m)
			}
		}
		moves = captures
		if len(moves) == 0 {
			return Material(b)
		}
	} else if ply == 0 {
		// Reverse stable MVV/LVA order matches order() in pyturochamp.py.
		reverseMoves(moves)
		sort.SliceStable(moves, func(i, j int) bool {
			return movePriority(b, moves[i]) > movePriority(b, moves[j])
		})
	}
	maximize := b.SideToMove == chess.White
	for _, m := range moves {
		next := b.MakeMove(m)
		s.history = append(s.history, next)
		value := s.visit(next, b, m, ply+1, alpha, beta)
		s.history = s.history[:len(s.history)-1]
		if s.stopped {
			return Material(b)
		}
		if maximize {
			if value >= beta {
				return beta
			}
			if value > alpha {
				alpha = value
			}
		} else {
			if value <= alpha {
				return alpha
			}
			if value < beta {
				beta = value
			}
		}
	}
	if maximize {
		return alpha
	}
	return beta
}

func movePriority(b *chess.Board, m chess.Move) int {
	attacker := b.Piece[m.From].Type() / 2
	if isCapture(b, m) {
		victim := b.Piece[m.To].Type() / 2
		if victim == 0 {
			victim = 1
		}
		return 10*victim - attacker
	}
	return attacker
}

func reverseMoves(moves []chess.Move) {
	for i, j := 0, len(moves)-1; i < j; i, j = i+1, j-1 {
		moves[i], moves[j] = moves[j], moves[i]
	}
}

// Keep Python's legal-move order: non-pawns, castles, pawn captures, single
// pushes, double pushes, en passant; descending squares within each group.
func legalMoves(b *chess.Board) []chess.Move {
	moves := b.LegalMoves()
	group := func(m chess.Move) int {
		if isCastle(b, m) {
			return 1
		}
		if b.Piece[m.From].Type() != chess.Pawn {
			return 0
		}
		if m.From.File() != m.To.File() {
			if b.Piece[m.To] == chess.NoPiece {
				return 5
			}
			return 2
		}
		if abs(int(m.To)-int(m.From)) == 16 {
			return 4
		}
		return 3
	}
	sort.Slice(moves, func(i, j int) bool {
		a, c := moves[i], moves[j]
		ga, gc := group(a), group(c)
		if ga != gc {
			return ga < gc
		}
		if a.From != c.From {
			return a.From > c.From
		}
		if a.To != c.To {
			return a.To > c.To
		}
		return a.Promotion.Type() > c.Promotion.Type()
	})
	return moves
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func selectIndex(list []Candidate, color int, o Options) int {
	err := float64(o.MoveError) / 10
	if rand.Float64() < float64(o.BlunderPercent)/100 {
		err = float64(o.BlunderError) / 10
	}
	if o.EasyLearn > 1 {
		lambda := o.EasyLambda
		if !(lambda > 0) {
			lambda = 2
		}
		limit := min(len(list)-1, o.EasyLearn-1)
		return int(math.Min(rand.ExpFloat64()/lambda, float64(limit)))
	}
	if o.PlayerAdvantage != 0 {
		for i, c := range list {
			if (color == chess.White && c.Material <= -float64(o.PlayerAdvantage)/10) ||
				(color == chess.Black && c.Material >= float64(o.PlayerAdvantage)/10) {
				return i
			}
		}
		for i, c := range list {
			if c.Material == 0 {
				return i
			}
		}
	}
	if err > 0 {
		choices := []int{}
		for i, c := range list {
			if math.Abs(c.Material-list[0].Material) < err {
				choices = append(choices, i)
			}
		}
		if len(choices) > 0 {
			return choices[rand.Intn(len(choices))]
		}
	}
	return 0
}
