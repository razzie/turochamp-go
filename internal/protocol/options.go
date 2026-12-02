package protocol

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/malbrecht/chess"
	tc "github.com/razzie/turochamp-go"
)

var spinOptions = []struct {
	name             string
	value, low, high int
}{
	{"maxplies", 1, 0, 127}, {"qplies", 7, 0, 128}, {"pstab", 0, 0, 1024},
	{"MoveError", 0, 0, 1024}, {"BlunderError", 0, 0, 1024}, {"BlunderPercent", 0, 0, 100},
	{"EasyLearn", 0, 0, 1024}, {"EasyLambda", 20, 1, 1024}, {"PlayerAdvantage", 0, -1024, 1024},
}

func (s *session) identify() {
	s.print("id name TuroChamp Go")
	s.print("id author Martin C. Doege (Python original); Go contributors")
	for _, o := range spinOptions {
		s.print("option name %s type spin default %d min %d max %d", o.name, o.value, o.low, o.high)
	}
	s.print("option name matetest type check default true")
	s.print("option name UCI_Chess960 type check default false")
	s.print("uciok")
}

func (s *session) setOption(fields []string) error {
	if len(fields) != 4 || fields[0] != "name" || fields[2] != "value" {
		return fmt.Errorf("expected setoption name OPTION value VALUE")
	}
	name, value := strings.ToLower(fields[1]), fields[3]
	if name == "matetest" || name == "uci_chess960" {
		if value != "true" && value != "false" {
			return fmt.Errorf("expected true or false")
		}
		if name == "matetest" {
			s.options.MateTest = value == "true"
		} else {
			s.chess960 = value == "true"
		}
		return nil
	}
	for _, o := range spinOptions {
		if strings.ToLower(o.name) != name {
			continue
		}
		n, err := number(value, o.low, o.high)
		if err != nil {
			return fmt.Errorf("%s: %w", o.name, err)
		}
		switch name {
		case "maxplies":
			s.options.MaxPlies = n
		case "qplies":
			s.options.QPlies = n
		case "pstab":
			s.options.PSTWeight = float64(n)
		case "moveerror":
			s.options.MoveError = n
		case "blundererror":
			s.options.BlunderError = n
		case "blunderpercent":
			s.options.BlunderPercent = n
		case "easylearn":
			s.options.EasyLearn = n
		case "easylambda":
			s.options.EasyLambda = float64(n) / 10
		case "playeradvantage":
			s.options.PlayerAdvantage = n
		}
		return nil
	}
	return fmt.Errorf("unknown option: %s", fields[1])
}

func (s *session) limits(fields []string) (tc.Options, time.Duration, bool, error) {
	o := s.options
	values := map[string]int64{}
	hold := false
	for i := 0; i < len(fields); i++ {
		name := fields[i]
		if name == "infinite" {
			hold = true
			continue
		}
		switch name {
		case "depth", "nodes", "movetime", "wtime", "btime", "winc", "binc", "movestogo":
		default:
			return o, 0, false, fmt.Errorf("unsupported go limit: %s", name)
		}
		i++
		if i >= len(fields) {
			return o, 0, false, fmt.Errorf("%s needs a value", name)
		}
		n, err := strconv.ParseInt(fields[i], 10, 64)
		if err != nil || n < 0 || n > 1e12 {
			return o, 0, false, fmt.Errorf("invalid %s", name)
		}
		if (name == "depth" || name == "nodes" || name == "movestogo") && n == 0 {
			return o, 0, false, fmt.Errorf("%s must be positive", name)
		}
		values[name] = n
	}
	if depth, ok := values["depth"]; ok {
		if depth > 128 {
			return o, 0, false, fmt.Errorf("depth must be at most 128")
		}
		o.MaxPlies = int(depth) - 1
	}
	if nodes, ok := values["nodes"]; ok {
		o.Nodes = uint64(nodes)
	}
	if ms, ok := values["movetime"]; ok {
		return o, time.Duration(max(int64(1), ms)) * time.Millisecond, false, nil
	}
	if hold {
		return o, 0, true, nil
	}
	clock, increment := "wtime", "winc"
	if s.game.Board().SideToMove == chess.Black {
		clock, increment = "btime", "binc"
	}
	if remaining, ok := values[clock]; ok {
		moves := values["movestogo"]
		if moves == 0 {
			moves = 30
		}
		ms := remaining/moves + values[increment]/2
		// Leave time for the GUI and scheduling overhead.
		ms = max(int64(1), min(ms, remaining/2))
		return o, time.Duration(ms) * time.Millisecond, false, nil
	}
	return o, 0, false, nil
}
