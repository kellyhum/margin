type Page = "pick" | "library" | "history" | "settings";

type HeaderProps = {
    current: Page;
};

// shared look for the nav links and pills
export function pillClass(isActive: boolean): string {
    if (isActive) {
        return "cursor-pointer rounded-md bg-accent/12 px-2.5 py-0.5 text-accent";
    }
    return "cursor-pointer rounded-md px-2.5 py-0.5 text-muted hover:text-ink";
}

export function Header({ current }: HeaderProps) {
    return (
        <header className="flex flex-wrap items-baseline justify-between gap-3">
            <a
                className="inline-flex items-center gap-2 text-row font-medium"
                href="/"
                aria-current={current === "pick" ? "page" : undefined}
            >
                <span
                    className="size-2.5 rounded-xs bg-accent"
                    aria-hidden="true"
                />
                margin
            </a>
            <nav className="flex gap-1 font-mono text-nav" aria-label="Main">
                <NavLink href="/library" isActive={current === "library"}>
                    library
                </NavLink>
                <NavLink href="/history" isActive={current === "history"}>
                    history
                </NavLink>
                <NavLink href="/settings" isActive={current === "settings"}>
                    settings
                </NavLink>
            </nav>
        </header>
    );
}

type NavLinkProps = {
    href: string;
    isActive: boolean;
    children: React.ReactNode;
};

function NavLink({ href, isActive, children }: NavLinkProps) {
    return (
        <a
            className={pillClass(isActive)}
            href={href}
            aria-current={isActive ? "page" : undefined}
        >
            {children}
        </a>
    );
}
