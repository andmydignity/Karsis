# Karsis Chess

A full, **zero-heap**, **zero-recursion** bitboard chess engine written in pure Standard-Mode Karsis (`.krs`).

## Highlights
- **Pure `.krs`**: 0 bytes of dynamic heap allocation, 0 recursion (Clause 10.3).
- **`bitset[64]` bitboards**: O(1) lookup-table `popcount64`, O(1) binary-search `ctz64`, Kernighan `clearLsb`, directional shifts with edge masks, and classical ray-sliding attack generation.
- **Complete legal move generator**: pawn pushes/double-pushes/captures/promotions, en passant, kingside/queenside castling, pin and check legality.
- **Deterministic Zobrist hashing**: SplitMix64 mixing via `<ct>` wrapping primitives with explicit `secret(...)`/`declassify(...)` boundaries.
- **PeSTO tapered evaluation**: middlegame/endgame piece-square tables, game-phase interpolation, bishop pair bonus, and doubled-pawn penalties.
- **Iterative explicit-stack search**: Negamax with Alpha-Beta pruning, Quiescence search, direct-mapped Zobrist Transposition Table (32,768 entries), iterative deepening, MVV-LVA capture ordering, killer moves, history heuristic, and PV extraction.
- **Exact Perft verification**: all 14 standard benchmark vectors match mathematically (`Startpos` D1–D3, `Kiwipete` D1–D3, Positions 3, 4, and 5).

## Build & Run

```bash
cd examples/karsis_chess
mkdir -p bin
../../karsisc -mode=app -hardened-checks=on -o bin/karsis_chess .
./bin/karsis_chess
```

## Layout

- `karsis/code/board/` — core types, `Move`, `Board`, `bitset[64]` ops, Zobrist hashing, FEN parser, UCI formatting, board printer
- `karsis/code/movegen/` — attack generation, pseudo-legal & legal move generator, iterative bulk-counting `perft`
- `karsis/code/eval/` — PeSTO tapered middlegame/endgame PSTs and static evaluator
- `karsis/code/search/` — Zobrist Transposition Table and iterative explicit-stack Negamax / Alpha-Beta / Quiescence searcher
- `karsis/code/main.krs` — Perft suite, tactical mate puzzles, and engine-vs-engine self-play showcase
