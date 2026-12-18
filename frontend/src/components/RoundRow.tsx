import { Link } from "react-router-dom";
import type { RoundSummary } from "../api";
import { PlanetLink } from "./PlanetLink";
import { dateTime, duration, outcomeLabel } from "../format";

export function OutcomeTag({ winner, outcome }: { winner: string; outcome: string }) {
  return <span className={`tag tag-${winner}`}>{outcomeLabel(outcome)}</span>;
}

/** One line of a rounds table. `extra` adds cells before the outcome. */
export function RoundRow({ round, extra }: { round: RoundSummary; extra?: React.ReactNode }) {
  return (
    <tr className={`round-row round-row-${round.winner}`}>
      <td className="num">
        <Link to={`/rounds/${round.server}/${round.roundId}`}>#{round.roundId}</Link>
      </td>
      <td>{round.planet ? <PlanetLink planet={round.planet} /> : "—"}</td>
      {extra}
      <td>
        <OutcomeTag winner={round.winner} outcome={round.outcome} />
      </td>
      <td className="num hide-sm">{duration(round.durationSeconds)}</td>
      <td className="num hide-sm">
        <span className="c-marine">{round.marinePlayers}</span>
        <span className="vs"> vs </span>
        <span className="c-xeno">{round.xenoPlayers}</span>
      </td>
      <td className="muted hide-md">{dateTime(round.startedAt)}</td>
    </tr>
  );
}

export function RoundTable({ children, extraHead }: { children: React.ReactNode; extraHead?: React.ReactNode }) {
  return (
    <div className="table-wrap">
      <table className="table">
        <thead>
          <tr>
            <th className="num">Round</th>
            <th>Planet</th>
            {extraHead}
            <th>Result</th>
            <th className="num hide-sm">Length</th>
            <th className="num hide-sm">Players</th>
            <th className="hide-md">Started</th>
          </tr>
        </thead>
        <tbody>{children}</tbody>
      </table>
    </div>
  );
}
