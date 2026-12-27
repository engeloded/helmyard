import { Link } from '@tanstack/react-router'

/** What an address that the app has no page for shows. */
export function NotFound() {
  return (
    <div className="space-y-2 py-10 text-center">
      <h1 className="text-xl font-semibold">Page not found</h1>
      <Link to="/" className="inline-flex min-tap-44 items-center text-sm underline underline-offset-2">
        Go to the sessions
      </Link>
    </div>
  )
}
