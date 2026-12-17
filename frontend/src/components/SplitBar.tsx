import { motion } from "motion/react";
import { marineShare } from "../format";

interface Props {
  marine: number;
  xeno: number;
  size?: "sm" | "lg";
  /** Show the win counts at the two ends. */
  counts?: boolean;
  /** Overrides the description read by screen readers. */
  label?: string;
}

/**
 * The tug-of-war bar: marine share grows from the left, xeno share fills the
 * rest. With no decided rounds the bar is shown empty.
 */
export function SplitBar({ marine, xeno, size = "sm", counts = true, label: custom }: Props) {
  const share = marineShare(marine, xeno);
  const pct = share === null ? 50 : share * 100;
  const label =
    custom ??
    (share === null
      ? "No decided rounds yet"
      : `Marines ${marine} wins, xenos ${xeno} wins (${Math.round(pct)}% marine)`);
  return (
    <div className={`split split-${size}`}>
      {counts && <span className="split-count split-count-marine">{marine}</span>}
      <div className={`split-track${share === null ? " split-empty" : ""}`} role="img" aria-label={label}>
        {share !== null && (
          <>
            <motion.div
              className="split-fill split-fill-marine"
              initial={{ width: "50%" }}
              animate={{ width: `${pct}%` }}
              transition={{ type: "spring", stiffness: 60, damping: 16, delay: 0.1 }}
            />
            <div className="split-fill split-fill-xeno" />
            <motion.div
              className="split-front"
              initial={{ left: "50%" }}
              animate={{ left: `${pct}%` }}
              transition={{ type: "spring", stiffness: 60, damping: 16, delay: 0.1 }}
            />
          </>
        )}
      </div>
      {counts && <span className="split-count split-count-xeno">{xeno}</span>}
    </div>
  );
}
