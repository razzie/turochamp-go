# TuroChamp Go

A Go reimplementation of the TUROCHAMP engine in
[mdoege/PyTuroChamp](https://github.com/mdoege/PyTuroChamp).
It runs as a standalone executable, with no Python runtime.

The port preserves Turing's piece values, rounded mobility, defended-piece and
pawn bonuses, king safety, castling bonuses, optional piece-square tables,
alpha-beta material search, capture extensions, and easy-play settings.
Material dominates the ranking; positional play breaks ties. The default is
one reply after each candidate move, with capture extensions up to seven plies
after the candidate.

The chess rules, move parsing, and Chess960 castling use
[malbrecht/chess](https://github.com/malbrecht/chess).

## Build and play

Requires Go 1.22 or later.

```sh
go build -buildvcs=false -o turochamp ./cmd/turochamp
./turochamp -console
```

In the console, play White using SAN (`e4`, `Nf3`, `O-O`) or coordinates
(`e2e4`, `g1f3`, `e1g1`). Enter `quit` to exit.

Without `-console`, the executable reads UCI or XBoard/CECP commands. Select
`turochamp` as an engine executable in a chess GUI. For example, a UCI session is:

```text
uci
isready
position startpos moves e2e4
go
```

Wait for `bestmove` before sending `quit`. UCI searches support `depth`,
`nodes`, `movetime`, `wtime`, `btime`, `winc`, `binc`, `movestogo`,
`infinite`, and `stop`. The engine stays responsive to `isready` while searching.
Depth counts the candidate move; `go depth 2` corresponds to `maxplies=1`.
Capture extensions may exceed that depth. Fixed-depth searches finish when
their work is complete, even if a time budget remains.

UCI options retain the Python names and units:

| Option | Default | Meaning |
| --- | ---: | --- |
| `maxplies` | 1 | Plies searched after the candidate move |
| `qplies` | 7 | Maximum capture-extension ply after the candidate |
| `pstab` | 0 | Piece-square table weight |
| `matetest` | true | Additional shallow mate and draw checks |
| `MoveError` | 0 | Random move selection tolerance, in decipawns |
| `BlunderError` | 0 | Tolerance on blunder moves, in decipawns |
| `BlunderPercent` | 0 | Probability of using BlunderError, in percent |
| `EasyLearn` | 0 | Choose among this many top moves |
| `EasyLambda` | 20 | Exponential selection parameter, in tenths |
| `PlayerAdvantage` | 0 | Target advantage for the human, in decipawns |
| `UCI_Chess960` | false | Use king-to-rook castling coordinates |

For example: `setoption name qplies value 5`.
In the Go API, `EasyLambda` uses its actual value (`2`, rather than `20`).

XBoard supports `new`, `force`, `go`, `usermove`, `setboard`, `undo`,
`remove`, `sd`, `ping`, and the `normal` and `fischerandom` variants.
It uses fixed-depth play; XBoard clock commands do not change the search budget.
Pondering and analysis mode are not implemented.

## Go API

```go
game, err := turochamp.NewGame("") // or a six-field FEN
if err != nil {
    return err
}
if err := game.Push("e4"); err != nil {
    return err
}
result := turochamp.Search(ctx, game, turochamp.DefaultOptions())
fmt.Println(turochamp.UCI(game.Board(), result.Move, false))
```

Import `github.com/razzie/turochamp-go` as `turochamp`. Search leaves the game
unchanged and accepts a context for cancellation. Cancellation returns the best
completed candidate or a legal fallback. `Result.Complete` reports whether all
candidates finished. A terminal position returns a null move (`0000`).
The game stores history for repetition claims. Do not modify a game or its
board while a search is running.

## Verification

```sh
go test ./...
go test -race ./...
go vet ./...
```

The tests compare moves and positional scores with checked-in Python reference
fixtures, exercise standard perft positions, and cover special moves, draws,
terminal positions, input validation, UCI, XBoard, cancellation, and time limits.
Go tests do not need Python. To regenerate the fixtures, install python-chess
and run:

```sh
python3 testdata/generate_reference.py /path/to/PyTuroChamp
```

## Scope and differences

This port covers `pyturochamp.py`, its piece-square tables, and its playing
interfaces. The repository's separate SOMA, Bernstein, Plankalkül, Shannon,
Torres, Bare, Newt, Random Mover, and Adaptive engines are not included.
The multiprocessing wrapper, opening book, automatic log files, and PGN files
are also omitted.

The port fixes terminal positions returning invalid moves or search bounds,
checks checkmates and stalemates at every search depth, sets the engine color before
positional evaluation, and implements XBoard `force` as a pause. These changes
can change choices in positions affected by the Python implementation's bugs.
The capture-only extension policy is otherwise retained, including when a
quiet check evasion would be possible. This is a historical engine intended
to reproduce its playing style.

The original Python source is public domain. See [NOTICE](NOTICE) for attribution
and dependency licensing.
