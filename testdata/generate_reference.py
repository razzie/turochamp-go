#!/usr/bin/env python3
"""Regenerate fixtures: PYTHONPATH=/path/to/python-chess python3 this.py /path/to/PyTuroChamp.

Python is used only to regenerate this file, never by the Go engine or tests.
"""
import contextlib
import io
import json
import pathlib
import random
import sys

sys.path.insert(0, sys.argv[1])
import chess
import pyturochamp as ptc

positions = [
    ("start", chess.STARTING_FEN),
    ("black opening", "rnbqkbnr/pppppppp/8/8/4P3/8/PPPP1PPP/RNBQKBNR b KQkq - 0 1"),
    ("CB Turing", "8/8/1KN5/8/3P4/3p4/P2k4/8 w - - 0 1"),
    ("promotion", "7k/1P3ppp/8/8/8/8/2K5/8 w - - 0 1"),
    ("castling", "r1bqk1nr/pppp1ppp/1bn1p3/8/2BP4/4PN2/PPP2PPP/RNBQK2R w KQkq - 1 5"),
    ("en passant", "4k3/8/8/3pP3/8/8/8/4K3 w - d6 0 1"),
    ("mate in one", "7k/5Q2/6K1/8/8/8/8/8 w - - 0 1"),
    ("capture tactics", "r2qkbnr/ppp2ppp/3p4/4N3/2BnP1b1/2N5/PPPP1PPP/R1BQ1RK1 b kq - 0 6"),
]
random.seed(20261202)
board = chess.Board()
for ply in range(1, 25):
    board.push(random.choice(list(board.legal_moves)))
    if ply in (6, 12, 24):
        positions.append((f"random ply {ply}", board.fen()))

fixtures = []
for name, fen in positions:
    for maxplies, qplies, pstab in [(1, 7, 0), (0, 3, 0), (1, 1, 0), (1, 7, 5)]:
        board = chess.Board(fen)
        ptc.MAXPLIES, ptc.QPLIES, ptc.PSTAB = maxplies, qplies, pstab
        ptc.COMPC = board.turn
        ptc.PLAYC = not board.turn
        fixture = dict(
            name=f"{name} depth={maxplies} q={qplies} pst={pstab}", fen=fen,
            maxplies=maxplies, qplies=qplies, pstab=pstab, material=ptc.getval(board),
        )
        fixture["positional"] = [ptc.getpos(board)]
        ptc.COMPC = not board.turn
        ptc.PLAYC = board.turn
        fixture["positional"].append(ptc.getpos(board))
        ptc.COMPC = board.turn
        ptc.PLAYC = not board.turn
        with contextlib.redirect_stdout(io.StringIO()):
            _, moves = ptc.getmove(board, silent=True)
        fixture["move"] = moves[0]
        fixtures.append(fixture)
pathlib.Path(__file__).with_name("reference.json").write_text(json.dumps(fixtures, indent=2) + "\n")
