import { Moon, Sun } from "lucide-react"
import { Button } from "@/components/ui/button"
import { useTheme } from "@/components/ui/theme-provider"
import { Tip } from '@/components/ui/tip'

// The live <meta name="theme-color"> sync (index.html ships a static dark
// default) lives in ThemeProvider, not here — ThemeProvider is the ONE
// component mounted unconditionally at the app root, so it stays correct
// even before ModeToggle mounts (e.g. RootLayout's token-gate screen renders
// before the routed shell). ModeToggle only flips the theme; see
// src/components/ui/theme-provider.tsx for the meta-sync effect.
export function ModeToggle() {
    const { mode, setTheme } = useTheme()

    return (
        <Tip label={mode === "dark" ? "Switch to light mode" : "Switch to dark mode"}>
          <Button
              variant="ghost"
              size="icon"
              onClick={() => {
                  setTheme(mode === "dark" ? "light" : "dark")
              }}
              className="min-tap-44 text-muted-foreground hover:bg-secondary/50 group"
              aria-label={mode === "dark" ? "Switch to light mode" : "Switch to dark mode"}
          >
              {mode === "dark" ? (
                  <Sun className="h-5 w-5 transition-all" />
              ) : (
                  <Moon className="h-5 w-5 transition-all" />
              )}
              <span className="sr-only">Toggle theme</span>
          </Button>
        </Tip>
    )
}
