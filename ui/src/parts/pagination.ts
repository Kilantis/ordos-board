import { createContext, useContext, useEffect, useState } from "react";
import { useLocation } from "@tanstack/react-router";

type Position = { key: string; cursors: string[]; index: number };
export const CursorPositions = createContext<Map<string, Position> | null>(
  null,
);

export function usePageCursor(filters: unknown) {
  const { pathname } = useLocation();
  const positions = useContext(CursorPositions);
  const key = JSON.stringify(filters);
  const savedKey = pathname + key;
  const [state, setState] = useState<Position>(
    () => positions?.get(savedKey) ?? { key, cursors: [""], index: 0 },
  );
  const current = state.key === key ? state : { key, cursors: [""], index: 0 };
  if (state.key !== key) setState(current);
  useEffect(() => {
    positions?.set(savedKey, current);
    if (positions && positions.size > 100)
      positions.delete(positions.keys().next().value!);
  }, [positions, savedKey, current]);
  const page = current.index + 1;
  return {
    page,
    cursor: current.cursors[current.index],
    go(requestedPage: number, next?: string) {
      if (requestedPage === 1) {
        setState({ key, cursors: [""], index: 0 });
        return;
      }
      if (requestedPage === page - 1 && page > 1)
        setState({ ...current, index: current.index - 1 });
      else if (requestedPage === page + 1 && next)
        setState({
          key,
          cursors: [...current.cursors.slice(0, current.index + 1), next],
          index: current.index + 1,
        });
    },
  };
}
