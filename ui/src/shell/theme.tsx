import { ThemeToggle } from "@kilantis/sienna/components/ThemeToggle";
import { useState } from "react";
import type { ReactElement } from "react";

export type Theme = "light" | "dark";

const themeKey = "ordos-board-theme";

const prefers = "(prefers-color-scheme: dark)";

/** Saved preference, falling back to the system theme. */
export function readTheme(): Theme {
  try {
    const savedTheme = window.localStorage.getItem(themeKey);
    if (savedTheme === "light" || savedTheme === "dark") return savedTheme;
  } catch {
    // Browser preferences may be unavailable; use the system theme.
  }
  return window.matchMedia(prefers).matches ? "dark" : "light";
}

/** Apply the theme without remounting the current page. */
export function applyTheme(theme: Theme): void {
  document.documentElement.dataset.theme = theme;
}

export function saveTheme(theme: Theme): void {
  applyTheme(theme);
  try {
    window.localStorage.setItem(themeKey, theme);
  } catch {
    // The selected theme still applies to this page.
  }
}

export function ThemeSwitch(): ReactElement {
  const [theme, setTheme] = useState<Theme>(readTheme);
  return (
    <ThemeToggle
      theme={theme}
      onThemeChange={(next) => {
        saveTheme(next);
        setTheme(next);
      }}
    />
  );
}
