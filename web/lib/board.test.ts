import { describe, expect, it } from "vitest";
import { LINES, emptyBoard, freeCells, otherMark, parseBoard, winningLine } from "@/lib/board";

describe("parseBoard", () => {
  // Example: "X.O......" → X at 0, O at 2, rest empty
  it("reads the server's board string", () => {
    const b = parseBoard("X.O......");
    expect(b[0]).toBe("X");
    expect(b[2]).toBe("O");
    expect(b.filter((sq) => sq === null)).toHaveLength(7);
  });

  // Example: "" → 9 empty squares
  it("treats missing or odd characters as empty", () => {
    expect(parseBoard("")).toEqual(emptyBoard());
    expect(parseBoard("x?O")).toEqual([null, null, "O", null, null, null, null, null, null]);
  });
});

describe("winningLine", () => {
  // Every one of the 8 lines, for both marks (16 boards).
  // Example: X on [0, 4, 8] → [0, 4, 8]
  it("finds every line for both marks", () => {
    for (const mark of ["X", "O"] as const) {
      for (const line of LINES) {
        const cells = Array(9).fill(".");
        for (const i of line) cells[i] = mark;
        expect(winningLine(parseBoard(cells.join("")))).toEqual(line);
      }
    }
  });

  // Example: "XOXXOOOXX" (full, no line) → null
  it("returns null without a line", () => {
    expect(winningLine(emptyBoard())).toBeNull();
    expect(winningLine(parseBoard("XX.OO...."))).toBeNull();
    expect(winningLine(parseBoard("XOXXOOOXX"))).toBeNull();
  });
});

describe("freeCells and otherMark", () => {
  // Example: "X.O.X...." → [1, 3, 5, 6, 7, 8]
  it("lists empty squares", () => {
    expect(freeCells(parseBoard("X.O.X...."))).toEqual([1, 3, 5, 6, 7, 8]);
    expect(freeCells(parseBoard("XOXXOOOXX"))).toEqual([]);
  });

  // Example: X ↔ O
  it("swaps marks", () => {
    expect(otherMark("X")).toBe("O");
    expect(otherMark("O")).toBe("X");
  });
});
