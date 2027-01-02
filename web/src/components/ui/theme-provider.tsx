import React, { createContext, useCallback, useContext, useEffect, useState, useSyncExternalStore } from "react"
import { useClockMode } from "@/components/ui/useClockMode"
import { paintBrowserBars } from "@/lib/palette"

export type Theme = "dark" | "light" | "system" | "auto"

const isTheme = (word: string | null): word is Theme => word === "dark" || word === "light" || word === "system" || word === "auto"

type ThemeProviderProps = {
    children: React.ReactNode
    defaultTheme?: Theme
    storageKey?: string
}

type ThemeProviderState = {
    theme: Theme
    /** What the page shows now: the theme, or the system's mode where the theme is "system". */
    mode: "dark" | "light"
    setTheme: (theme: Theme) => void
    /** The one click between day and night. On Auto it holds until the next switch. */
    flip: () => void
}

const initialState: ThemeProviderState = {
    theme: "system",
    mode: "dark",
    setTheme: () => null,
    flip: () => null,
}

const SYSTEM_DARK = "(prefers-color-scheme: dark)"

/** Whether the system is in its dark mode, also after it changes. */
const useSystemDark = (isAsked: boolean) =>
    useSyncExternalStore(
        useCallback((changed: () => void) => {
            if (!isAsked) return () => {}
            const query = window.matchMedia(SYSTEM_DARK)
            query.addEventListener("change", changed)
            return () => query.removeEventListener("change", changed)
        }, [isAsked]),
        () => isAsked && window.matchMedia(SYSTEM_DARK).matches
    )

const ThemeProviderContext = createContext<ThemeProviderState>(initialState)

export function ThemeProvider({
    children,
    defaultTheme = "dark",
    storageKey = "vite-ui-theme",
    ...props
}: ThemeProviderProps) {
    const [theme, setTheme] = useState<Theme>(
        () => (localStorage.getItem(storageKey) as Theme) || defaultTheme
    )

    const systemDark = useSystemDark(theme === "system")
    const clock = useClockMode(theme === "auto", `${storageKey}-hold`)
    const mode = theme === "auto" ? clock.mode : theme === "system" ? (systemDark ? "dark" : "light") : theme

    useEffect(() => {
        const root = window.document.documentElement

        root.classList.remove("light", "dark")
        root.classList.add(mode)
        // Also where there is no toggle, as on the login page.
        paintBrowserBars()
    }, [mode])

    // Chosen in another pane or window of this browser.
    useEffect(() => {
        const onStorage = (event: StorageEvent) => {
            if (event.key === storageKey && isTheme(event.newValue)) setTheme(event.newValue)
        }
        window.addEventListener("storage", onStorage)
        return () => window.removeEventListener("storage", onStorage)
    }, [storageKey])

    function choose(next: Theme) {
        localStorage.setItem(storageKey, next)
        if (next === "auto") clock.restart()
        setTheme(next)
    }

    const value = {
        theme,
        mode,
        setTheme: choose,
        flip: () => {
            const other = mode === "dark" ? "light" : "dark"
            if (theme === "auto") clock.hold(other)
            else choose(other)
        },
    }

    return (
        <ThemeProviderContext.Provider {...props} value={value}>
            {children}
        </ThemeProviderContext.Provider>
    )
}

export const useTheme = () => {
    const context = useContext(ThemeProviderContext)

    if (context === undefined)
        throw new Error("useTheme must be used within a ThemeProvider")

    return context
}
