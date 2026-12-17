import "@workspace/ui/globals.css"
import {
  HeadContent,
  Scripts,
  createRootRouteWithContext,
} from "@tanstack/react-router"
import {
  ThemeProvider,
  useTheme,
} from "@workspace/ui/components/theme-provider"
import { defaultTheme, themeStorageKey } from "@/lib/app-shell/theme"
import { NotFound } from "@/components/feedback/not-found"
import type { QueryClient } from "@tanstack/react-query"
import { RootComponent as RootContent } from "@/components/app-shell/root-layout"
import { RouteErrorBoundary } from "@/components/feedback/route-error"
import { Toaster } from "sonner"
import dmSansLatinUrl from "@fontsource-variable/dm-sans/files/dm-sans-latin-wght-normal.woff2?url"
import { useEffect } from "react"

type RouterContext = {
  queryClient: QueryClient
}

export const Route = createRootRouteWithContext<RouterContext>()({
  staticData: {
    breadcrumb: { label: "Home", link: { to: "/" } },
  },
  head: () => ({
    meta: [
      {
        charSet: "utf-8",
      },
      {
        name: "viewport",
        content: "width=device-width, initial-scale=1",
      },
      {
        title: "Kamino",
      },
      {
        name: "description",
        content: "Internal virtual machine, pod, and Proxmox management.",
      },
      {
        name: "robots",
        content: "noindex, nofollow",
      },
      {
        property: "og:image",
        content: "/kamino.svg",
      },
    ],
    links: [
      {
        rel: "icon",
        type: "image/svg+xml",
        href: "/kamino.svg",
      },
    ],
  }),
  shellComponent: RootShell,
  component: RootComponent,
  notFoundComponent: NotFound,
  errorComponent: RouteErrorBoundary,
})

function RootComponent() {
  return (
    <ThemeProvider defaultTheme={defaultTheme} storageKey={themeStorageKey}>
      <ThemeHotkey />
      <RootContent />
      <Toaster />
    </ThemeProvider>
  )
}

const themeScript = `
(() => {
  globalThis.__zod_globalConfig = {
    ...globalThis.__zod_globalConfig,
    jitless: true,
  }

  const storageKey = ${JSON.stringify(themeStorageKey)}
  const defaultTheme = ${JSON.stringify(defaultTheme)}
  const root = document.documentElement
  const storedTheme = localStorage.getItem(storageKey)
  const theme = storedTheme === "light" || storedTheme === "dark" || storedTheme === "system"
    ? storedTheme
    : defaultTheme
  const resolvedTheme = theme === "system"
    ? (window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light")
    : theme

  root.classList.remove("light", "dark")
  root.classList.add(resolvedTheme)
  root.style.colorScheme = resolvedTheme
})()
`

const routePendingCriticalCss = `
@font-face {
  font-family: "DM Sans Variable";
  font-style: normal;
  font-display: block;
  font-weight: 100 1000;
  src: url("${dmSansLatinUrl}") format("woff2-variations");
}

:root {
  --route-pending-background: oklch(1 0 0);
  --route-pending-foreground: oklch(0.56 0.021 213.5);
}

.dark {
  --route-pending-background: oklch(0.148 0.004 228.8);
  --route-pending-foreground: oklch(0.723 0.014 214.4);
}

html,
body {
  min-height: 100%;
  margin: 0;
}

html {
  scrollbar-gutter: stable;
}

[data-route-pending] {
  display: flex;
  min-height: 100svh;
  align-items: center;
  justify-content: center;
  gap: 0.75rem;
  background: var(--route-pending-background);
  color: var(--route-pending-foreground);
  font: 0.875rem/1.25rem "DM Sans Variable", sans-serif;
}

[data-route-pending-label] {
  inline-size: 6.9375rem;
  visibility: hidden;
  white-space: nowrap;
}

.route-pending-font-ready [data-route-pending-label] {
  visibility: visible;
}

[data-route-pending] svg {
  width: 1.25rem;
  height: 1.25rem;
  animation: route-pending-spin 1s linear infinite;
}

@keyframes route-pending-spin {
  to {
    transform: rotate(360deg);
  }
}

@media (prefers-reduced-motion: reduce) {
  [data-route-pending] svg {
    animation: none;
  }
}
`

const routePendingFontScript = `
document.fonts
  .load('400 14px "DM Sans Variable"', 'Loading Kamino...')
  .then((fonts) => {
    if (fonts.length > 0) {
      document.documentElement.classList.add("route-pending-font-ready")
    }
  })
  .catch(() => {})
`

function RootShell({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en" suppressHydrationWarning>
      <head>
        <link
          rel="preload"
          href={dmSansLatinUrl}
          as="font"
          type="font/woff2"
          crossOrigin="anonymous"
        />
        <script>{themeScript}</script>
        <style>{routePendingCriticalCss}</style>
        <script>{routePendingFontScript}</script>
        <HeadContent />
      </head>
      <body>
        {children}
        <Scripts />
      </body>
    </html>
  )
}

function ThemeHotkey() {
  const { resolvedTheme, setTheme } = useTheme()

  useEffect(() => {
    function onKeyDown(event: KeyboardEvent) {
      const target = event.target
      if (
        target instanceof HTMLInputElement ||
        target instanceof HTMLTextAreaElement ||
        target instanceof HTMLSelectElement ||
        (target instanceof HTMLElement && target.isContentEditable)
      ) {
        return
      }

      if (
        (event.key !== "d" && event.key !== "D") ||
        !event.shiftKey ||
        !(event.metaKey || event.ctrlKey)
      ) {
        return
      }

      event.preventDefault()
      setTheme(resolvedTheme === "dark" ? "light" : "dark")
    }

    document.addEventListener("keydown", onKeyDown)
    return () => document.removeEventListener("keydown", onKeyDown)
  }, [resolvedTheme, setTheme])

  return null
}
