import { Header } from "../components/Header";

export function NotFound() {
    const path = window.location.pathname;

    return (
        <div className="mx-auto flex max-w-170 flex-col gap-8 px-6 py-12">
            <Header />

            <main className="flex flex-col gap-3">
                <p className="font-mono text-xs text-muted">404</p>
                <h1 className="text-title font-medium tracking-tight">
                    nothing here
                </h1>
                <p className="font-mono text-sm text-muted">
                    <span className="text-ink">{path}</span> doesn't exist
                    (yet).
                </p>
                <a
                    className="mt-3 w-fit font-mono text-sm text-accent hover:underline"
                    href="/"
                >
                    ← back to your pick
                </a>
            </main>
        </div>
    );
}
