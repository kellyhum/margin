import { pillClass } from "@margin/shared/lib/pillClass";

type Page = "pick" | "library" | "history" | "settings";

type HeaderProps = {
    current?: Page; // leave out on pages that aren't in the nav (e.g. not found)
};

export function Header({ current }: HeaderProps) {
    return (
        <header className="flex flex-wrap items-baseline justify-between gap-3">
            <a
                className="inline-flex items-center gap-2 text-row font-medium"
                href="/"
            >
                <span
                    className="size-2.5 rounded-xs bg-accent"
                    aria-hidden="true"
                />
                margin
            </a>
            <nav className="flex gap-1 font-mono text-nav" aria-label="Main">
                <NavLink href="/" isActive={current === "pick"}>
                    pick
                </NavLink>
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
