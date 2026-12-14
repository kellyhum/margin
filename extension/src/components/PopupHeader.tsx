const siteUrl = import.meta.env.VITE_SITE_URL;

export function PopupHeader() {
    return (
        <header className="flex items-baseline justify-between">
            <span className="inline-flex items-center gap-2 text-row font-medium">
                <span
                    className="size-2.5 rounded-xs bg-accent"
                    aria-hidden="true"
                />
                margin
            </span>
            <nav className="flex gap-3.5 font-mono text-xs">
                <a
                    className="text-muted hover:text-ink"
                    href={`${siteUrl}/library`}
                    target="_blank"
                    rel="noreferrer"
                >
                    library ↗
                </a>
                <a
                    className="text-muted hover:text-ink"
                    href={`${siteUrl}/settings`}
                    target="_blank"
                    rel="noreferrer"
                >
                    settings ↗
                </a>
            </nav>
        </header>
    );
}
