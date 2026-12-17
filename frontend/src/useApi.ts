import { useEffect, useState } from "react";

export type Loadable<T> =
  | { status: "loading"; data?: T }
  | { status: "ready"; data: T }
  | { status: "error"; error: Error; data?: undefined };

/**
 * Runs an API call whenever `deps` change. While a new request is in flight
 * the previous data stays available so lists do not flicker.
 */
export function useApi<T>(load: (signal: AbortSignal) => Promise<T>, deps: unknown[]): Loadable<T> {
  const [state, setState] = useState<Loadable<T>>({ status: "loading" });
  useEffect(() => {
    const ctrl = new AbortController();
    setState((prev) => ({ status: "loading", data: prev.data }));
    load(ctrl.signal).then(
      (data) => setState({ status: "ready", data }),
      (error: Error) => {
        if (!ctrl.signal.aborted) setState({ status: "error", error });
      },
    );
    return () => ctrl.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps);
  return state;
}
