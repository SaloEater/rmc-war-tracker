import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from "react";
import { api, type Me } from "./api";

interface MeState {
  /** undefined while the first request is in flight. */
  me: Me | undefined;
  error: Error | undefined;
  /** Re-reads the visitor's state, e.g. after logging out. */
  reload: () => Promise<void>;
}

const MeContext = createContext<MeState>({ me: undefined, error: undefined, reload: async () => {} });

/** Loads who the visitor is once and shares it with the whole site. */
export function MeProvider({ children }: { children: ReactNode }) {
  const [me, setMe] = useState<Me>();
  const [error, setError] = useState<Error>();
  const reload = useCallback(
    () =>
      api.me().then(
        (m) => {
          setMe(m);
          setError(undefined);
        },
        (e: Error) => setError(e),
      ),
    [],
  );
  useEffect(() => {
    void reload();
  }, [reload]);
  return <MeContext.Provider value={{ me, error, reload }}>{children}</MeContext.Provider>;
}

export const useMe = () => useContext(MeContext);
