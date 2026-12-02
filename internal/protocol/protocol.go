// Package protocol provides UCI, XBoard/CECP, and console interfaces.
package protocol

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/malbrecht/chess"
	tc "github.com/razzie/turochamp-go"
)

type session struct {
	out           io.Writer
	mu            sync.Mutex
	game          *tc.Game
	options       tc.Options
	chess960, uci bool
	engineSide    int
	cancel        context.CancelFunc
	done          chan struct{}
}

func (s *session) print(format string, args ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fmt.Fprintf(s.out, format+"\n", args...)
}

func (s *session) stop() {
	if s.cancel != nil {
		s.cancel()
		<-s.done
		s.cancel = nil
	}
}

// Run detects UCI or XBoard commands on standard input. Searches run separately
// so isready, stop, and quit remain responsive.
func Run(in io.Reader, out io.Writer) error {
	g, _ := tc.NewGame("")
	s := &session{out: out, game: g, options: tc.DefaultOptions(), engineSide: -1}
	defer s.stop()
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "quit":
			return nil
		case "uci":
			s.stop()
			s.uci = true
			s.identify()
		case "isready":
			s.print("readyok")
		case "stop", "?":
			s.stop()
		case "ucinewgame", "new":
			s.stop()
			s.game, _ = tc.NewGame("")
			if !s.uci {
				s.engineSide = chess.Black
			}
		case "position":
			s.stop()
			next, err := position(fields[1:], s.chess960)
			if err != nil {
				s.failure(err)
			} else {
				s.game = next
			}
		case "setoption":
			s.stop()
			if err := s.setOption(fields[1:]); err != nil {
				s.failure(err)
			}
		case "go":
			s.stop()
			if s.uci {
				o, budget, hold, err := s.limits(fields[1:])
				if err != nil {
					s.failure(err)
					continue
				}
				s.start(o, budget, hold)
			} else {
				s.engineSide = s.game.Board().SideToMove
				s.start(s.options, 0, false)
			}
		case "xboard":
			s.stop()
			s.uci = false
		case "protover":
			s.print("feature myname=\"TuroChamp Go\" setboard=1 usermove=1 ping=1 sigint=0 sigterm=0 colors=0 reuse=1 analyze=0 variants=\"normal,fischerandom\" done=1")
		case "ping":
			if len(fields) == 2 {
				s.print("pong %s", fields[1])
			}
		case "force", "result":
			s.stop()
			s.engineSide = -1
		case "setboard":
			s.stop()
			next, err := tc.NewGame(strings.Join(fields[1:], " "))
			if err != nil {
				s.failure(err)
			} else {
				s.game = next
			}
		case "undo", "remove":
			s.stop()
			n := 1
			if fields[0] == "remove" {
				n = 2
			}
			for i := 0; i < n; i++ {
				if err := s.game.Undo(); err != nil {
					s.failure(err)
					break
				}
			}
		case "sd":
			s.stop()
			if len(fields) != 2 {
				s.failure(fmt.Errorf("sd needs a depth"))
				continue
			}
			depth, err := number(fields[1], 1, 128)
			if err != nil {
				s.failure(err)
			} else {
				s.options.MaxPlies = depth - 1
			}
		case "variant":
			s.stop()
			if len(fields) != 2 || (fields[1] != "normal" && fields[1] != "fischerandom") {
				s.failure(fmt.Errorf("unsupported variant"))
			} else {
				s.chess960 = fields[1] == "fischerandom"
			}
		case "accepted", "rejected", "random", "hard", "easy", "post", "nopost", "level", "st", "time", "otim", "computer", "name", "rating", "ics", "hint", "book":
			// TUROCHAMP uses fixed depth unless a UCI search supplies a limit.
		default:
			if s.uci {
				continue
			}
			s.stop()
			move := line
			if fields[0] == "usermove" {
				move = strings.Join(fields[1:], " ")
			}
			if err := s.game.Push(move); err != nil {
				s.failure(err)
				continue
			}
			if s.game.Board().SideToMove == s.engineSide {
				s.start(s.options, 0, false)
			}
		}
	}
	return scanner.Err()
}

func (s *session) failure(err error) {
	if s.uci {
		s.print("info string %s", err)
	} else {
		s.print("Error (%s)", err)
	}
}

func (s *session) start(o tc.Options, budget time.Duration, hold bool) {
	ctx, cancel := context.WithCancel(context.Background())
	if budget > 0 {
		cancel()
		ctx, cancel = context.WithTimeout(context.Background(), budget)
	}
	s.cancel, s.done = cancel, make(chan struct{})
	g, uci, chess960, done := s.game, s.uci, s.chess960, s.done
	go func() {
		defer close(done)
		defer cancel()
		r := tc.Search(ctx, g, o)
		if hold {
			<-ctx.Done()
		}
		move := tc.UCI(g.Board(), r.Move, chess960)
		if uci {
			s.print("info depth %d seldepth %d score cp %d time %d nodes %d pv %s",
				o.MaxPlies+1, max(o.MaxPlies, o.QPlies)+1, r.Score, r.Elapsed.Milliseconds(), r.Nodes, move)
			s.print("bestmove %s", move)
		} else if r.Move != chess.NullMove {
			move = tc.UCI(g.Board(), r.Move, false)
			if chess960 && g.Board().Piece[r.Move.From].Type() == chess.King &&
				g.Board().Piece[r.Move.To] == chess.Piece(chess.Rook|g.Board().SideToMove) {
				move = r.Move.San(g.Board())
			}
			if err := g.Push(tc.UCI(g.Board(), r.Move, true)); err != nil {
				s.failure(err)
				return
			}
			s.print("move %s", move)
			if result := g.Outcome(); result != "*" {
				s.print("%s {Game over}", result)
			}
		} else {
			s.print("%s {Game over}", g.Outcome())
		}
	}()
}

func position(fields []string, chess960 bool) (*tc.Game, error) {
	if len(fields) == 0 {
		return nil, fmt.Errorf("position needs startpos or fen")
	}
	fen, rest := "", fields[1:]
	switch fields[0] {
	case "startpos":
	case "fen":
		if len(rest) < 6 {
			return nil, fmt.Errorf("position fen needs six fields")
		}
		fen, rest = strings.Join(rest[:6], " "), rest[6:]
	default:
		return nil, fmt.Errorf("position needs startpos or fen")
	}
	g, err := tc.NewGame(fen)
	if err != nil {
		return nil, err
	}
	if len(rest) > 0 {
		if rest[0] != "moves" {
			return nil, fmt.Errorf("expected moves")
		}
		for _, text := range rest[1:] {
			found := false
			for _, m := range g.Board().LegalMoves() {
				if tc.UCI(g.Board(), m, chess960) == text {
					found = true
					break
				}
			}
			if !found {
				return nil, fmt.Errorf("illegal UCI move: %s", text)
			}
			if err := g.Push(text); err != nil {
				return nil, err
			}
		}
	}
	return g, nil
}

func number(text string, low, high int) (int, error) {
	n, err := strconv.Atoi(text)
	if err != nil || n < low || n > high {
		return 0, fmt.Errorf("expected integer from %d to %d", low, high)
	}
	return n, nil
}
