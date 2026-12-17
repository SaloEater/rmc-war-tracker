import type { ReactNode } from "react";
import { ApiError } from "../api";
import type { Loadable } from "../useApi";

export function Notice({ title, text, children }: { title: string; text?: string; children?: ReactNode }) {
  return (
    <div className="notice" role="status">
      <h2>{title}</h2>
      {text && <p>{text}</p>}
      {children}
    </div>
  );
}

/** Renders the loading and error states of a request; returns null once data is there. */
export function Pending({ state, what }: { state: Loadable<unknown>; what: string }) {
  if (state.status === "error") {
    const notFound = state.error instanceof ApiError && state.error.status === 404;
    return notFound ? (
      <Notice title={`No such ${what}`} text="It may have been removed, or the link is wrong." />
    ) : (
      <Notice title="Could not load data" text={`The server did not answer (${state.error.message}). Try again in a moment.`} />
    );
  }
  if (state.data === undefined) return <div className="loading" role="status" aria-label="Loading" />;
  return null;
}
