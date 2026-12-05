import { useCallback, useEffect, useReducer, useRef } from "react";
import { serverUrl } from "@/lib/config";
import { type GameState, gameReducer, initialState } from "@/lib/game";
import { move as moveMsg, quit, requeue } from "@/lib/protocol";
import { type GameSocket, openGameSocket } from "@/lib/socket";

/** What useGame gives a component: the state and the actions. */
export interface GameControls {
  state: GameState;
  connect(name: string): void;
  move(cell: number): void;
  playAgain(): void;
  leave(): void;
  reset(): void;
}

/**
 * useGame runs one game connection for a component. The state comes from
 * gameReducer; the hook only wires the reducer to a WebSocket.
 *
 * The socket lives in a ref, not in state: it's not something to draw,
 * and changing it must not re-render. Each connection gets a number
 * (`generation`) so that a late close from an old socket can't mark a
 * newer connection as lost.
 *
 * Example:
 *
 *   const { state, connect, move } = useGame();
 *   connect("ann");          // state.phase: connecting → waiting → playing
 *   move(4);                 // when it's our turn
 */
export function useGame(url: string = serverUrl()): GameControls {
  const [state, dispatch] = useReducer(gameReducer, initialState);
  const socket = useRef<GameSocket | null>(null);
  const generation = useRef(0);

  // Hang up when the component goes away (e.g. the tab navigates).
  useEffect(() => () => socket.current?.close(), []);

  const connect = useCallback(
    (name: string) => {
      socket.current?.close();
      const gen = ++generation.current;
      dispatch({ kind: "connect", name });
      socket.current = openGameSocket(url, name, {
        onMessage: (msg) => {
          if (gen === generation.current) dispatch({ kind: "server", msg, at: Date.now() });
        },
        onClose: () => {
          if (gen === generation.current) dispatch({ kind: "closed" });
        },
      });
    },
    [url],
  );

  const move = useCallback((cell: number) => {
    socket.current?.send(moveMsg(cell));
    dispatch({ kind: "move_sent", cell });
  }, []);

  const playAgain = useCallback(() => {
    socket.current?.send(requeue());
    dispatch({ kind: "requeue_sent" });
  }, []);

  const leave = useCallback(() => {
    socket.current?.send(quit());
    dispatch({ kind: "left" });
    socket.current?.close();
    socket.current = null;
  }, []);

  const reset = useCallback(() => dispatch({ kind: "reset" }), []);

  return { state, connect, move, playAgain, leave, reset };
}
