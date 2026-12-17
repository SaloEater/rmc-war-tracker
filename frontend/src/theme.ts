import { useEffect, useState } from "react";

export type Theme = "neutral" | "marine" | "xeno";
export const THEMES: { id: Theme; label: string }[] = [
  { id: "marine", label: "Marine" },
  { id: "neutral", label: "Neutral" },
  { id: "xeno", label: "Hive" },
];

function initial(): Theme {
  const t = document.documentElement.dataset.theme;
  return t === "marine" || t === "xeno" ? t : "neutral";
}

/** The active theme, mirrored to <html data-theme> and localStorage. */
export function useTheme(): [Theme, (t: Theme) => void] {
  const [theme, setTheme] = useState<Theme>(initial);
  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    try {
      localStorage.setItem("theme", theme);
    } catch {
      // storage unavailable: the theme just won't persist
    }
  }, [theme]);
  return [theme, setTheme];
}
