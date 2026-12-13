"use client";

import React, { createContext, useCallback, useContext, useEffect, useState } from "react";
import { apiFetch, UsageSummaryOut } from "./api";

type Theme = "light" | "dark";

interface AppContextValue {
  simulateDays: number;
  setSimulateDays: (d: number) => void;
  usage: UsageSummaryOut | null;
  refreshUsage: () => Promise<void>;
  theme: Theme;
  toggleTheme: () => void;
}

const AppContext = createContext<AppContextValue>({
  simulateDays: 0,
  setSimulateDays: () => {},
  usage: null,
  refreshUsage: async () => {},
  theme: "light",
  toggleTheme: () => {},
});

export function AppProvider({ children }: { children: React.ReactNode }) {
  const [simulateDays, setSimulateDays] = useState(0);
  const [usage, setUsage] = useState<UsageSummaryOut | null>(null);
  const [theme, setTheme] = useState<Theme>("light");

  useEffect(() => {
    const stored = typeof window !== "undefined" ? localStorage.getItem("cognity-theme") : null;
    const prefersDark =
      typeof window !== "undefined" && window.matchMedia("(prefers-color-scheme: dark)").matches;
    const initial: Theme = stored === "dark" || stored === "light" ? stored : prefersDark ? "dark" : "light";
    setTheme(initial);
    document.documentElement.classList.toggle("dark", initial === "dark");
  }, []);

  const toggleTheme = useCallback(() => {
    setTheme((prev) => {
      const next: Theme = prev === "dark" ? "light" : "dark";
      document.documentElement.classList.toggle("dark", next === "dark");
      try {
        localStorage.setItem("cognity-theme", next);
      } catch {
        // ignore storage errors
      }
      return next;
    });
  }, []);

  const refreshUsage = useCallback(async () => {
    try {
      const data = await apiFetch<UsageSummaryOut>("/api/usage/summary");
      setUsage(data);
    } catch {
      // ignore transient startup errors
    }
  }, []);

  useEffect(() => {
    refreshUsage();
    const timer = setInterval(refreshUsage, 20000);
    return () => clearInterval(timer);
  }, [refreshUsage]);

  return (
    <AppContext.Provider value={{ simulateDays, setSimulateDays, usage, refreshUsage, theme, toggleTheme }}>
      {children}
    </AppContext.Provider>
  );
}

export function useAppContext() {
  return useContext(AppContext);
}
