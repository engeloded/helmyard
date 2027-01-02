import type { Config } from "tailwindcss";

const config: Config = {
    darkMode: "class",
    content: [
        "./index.html",
        "./src/**/*.{js,ts,jsx,tsx}",
    ],
    theme: {
        extend: {
            fontFamily: { sans: ["'Geist'", 'system-ui', 'sans-serif'], mono: ["'JetBrains Mono'", 'monospace'], display: ["'Young Serif'", 'Georgia', 'serif'] },
            colors: {
                background: 'hsl(var(--background))',
                foreground: 'hsl(var(--foreground))',
                card: {
                    DEFAULT: 'hsl(var(--card))',
                    foreground: 'hsl(var(--card-foreground))'
                },
                popover: {
                    DEFAULT: 'hsl(var(--popover))',
                    foreground: 'hsl(var(--popover-foreground))'
                },
                primary: {
                    DEFAULT: 'hsl(var(--primary))',
                    foreground: 'hsl(var(--primary-foreground))'
                },
                secondary: {
                    DEFAULT: 'hsl(var(--secondary))',
                    foreground: 'hsl(var(--secondary-foreground))'
                },
                muted: {
                    DEFAULT: 'hsl(var(--muted))',
                    foreground: 'hsl(var(--muted-foreground))'
                },
                accent: {
                    DEFAULT: 'hsl(var(--accent))',
                    foreground: 'hsl(var(--accent-foreground))'
                },
                destructive: {
                    DEFAULT: 'hsl(var(--destructive))',
                    foreground: 'hsl(var(--destructive-foreground))',
                    // Readable destructive BODY TEXT (error copy on --background/--card
                    // or the soft bg-destructive/10 tint) — distinct from DEFAULT (a
                    // fill meant to carry `foreground` on top of it, sub-AA as text
                    // itself) and from `foreground` (near-white, tuned for that fill,
                    // not for the app's light surfaces). See index.css.
                    text: 'hsl(var(--destructive-text))',
                    // The tint and edge of an error banner.
                    soft: 'hsl(var(--destructive-soft))',
                    border: 'hsl(var(--destructive-border))'
                },
                // What the agent does, in the palette's own colour.
                telemetry: {
                    DEFAULT: 'hsl(var(--telemetry))',
                    foreground: 'hsl(var(--telemetry-foreground))',
                    soft: 'hsl(var(--telemetry-soft))',
                    border: 'hsl(var(--telemetry-border))'
                },
                // Warning affordance — a "be careful" callout accent, token-backed in
                // both modes, distinct from `primary` and `destructive` (red).
                warning: {
                    DEFAULT: 'hsl(var(--warning))',
                    foreground: 'hsl(var(--warning-foreground))',
                    soft: 'hsl(var(--warning-soft))',
                    border: 'hsl(var(--warning-border))'
                },
                // A finished turn that the user has not seen.
                news: {
                    DEFAULT: 'hsl(var(--news))',
                    text: 'hsl(var(--news-text))',
                    soft: 'hsl(var(--news-soft))',
                    border: 'hsl(var(--news-border))'
                },
                // The amber light on what needs the user, and the light of a live session. Never text.
                signal: 'hsl(var(--signal))',
                glow: 'hsl(var(--glow))',
                // Success affordance — the emerald/healthy accent (active status, healthy
                // checks, positive outcomes), token-backed in both modes, distinct from
                // `primary`, `warning` (be-careful amber), and `destructive`
                // (red). The DEFAULT doubles as emerald text-on-background and an emerald
                // fill (bg-success) carrying text-success-foreground.
                success: {
                    DEFAULT: 'hsl(var(--success))',
                    foreground: 'hsl(var(--success-foreground))',
                    soft: 'hsl(var(--success-soft))',
                    border: 'hsl(var(--success-border))'
                },
                // Dialog/sheet/alert-dialog backdrop scrim (bg-overlay/80 replaces the
                // raw bg-black/80 literal all three overlay primitives shared).
                overlay: 'hsl(var(--overlay))',
                border: 'hsl(var(--border))',
                input: 'hsl(var(--input))',
                ring: 'hsl(var(--ring))'
            },
            // One radius scale, derived from --radius in index.css.
            borderRadius: {
                lg: 'var(--radius)',
                md: 'calc(var(--radius) - 2px)',
                sm: 'calc(var(--radius) - 8px)',
                xl: 'calc(var(--radius) + 2px)',
                '2xl': 'calc(var(--radius) + 6px)'
            },
            animation: {
                'spin-slow': 'spin 10s linear infinite',
            }
        }
    },
    plugins: [],
};
export default config;
