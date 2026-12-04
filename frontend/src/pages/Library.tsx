import { useEffect, useRef, useState } from "react";
import type { Link } from "../lib/types";
import { fetchLinks } from "../lib/api";
import { formatDuration, monthLabel, readingMinutes } from "../lib/format";
import { LinkRow } from "../components/LinkRow";

type Status = "unread" | "read" | "all";
type Length = "any" | "short" | "medium" | "long";

type Filters = {
    search: string;
    status: Status;
    type: string;
    length: Length;
};

type MonthGroup = {
    label: string;
    links: Link[];
};

const defaultFilters: Filters = {
    search: "",
    status: "unread",
    type: "all",
    length: "any",
};

// ---------- filtering ----------

function matchesStatus(link: Link, status: Status): boolean {
    if (status === "unread") {
        return link.ReadAt === null;
    }
    if (status === "read") {
        return link.ReadAt !== null;
    }
    return true;
}

function matchesType(link: Link, type: string): boolean {
    if (type === "all") {
        return true;
    }
    return link.Type === type;
}

function matchesLength(link: Link, length: Length): boolean {
    if (length === "any") {
        return true;
    }

    const minutes = readingMinutes(link.EstimatedSecs);
    if (minutes === null) {
        return false;
    }

    if (length === "short") {
        return minutes < 5;
    }
    if (length === "medium") {
        return minutes >= 5 && minutes < 15;
    }
    return minutes >= 15;
}

function matchesSearch(link: Link, search: string): boolean {
    const query = search.trim().toLowerCase();
    if (query === "") {
        return true;
    }

    const title = link.Title.toLowerCase();
    const url = link.Url.toLowerCase();
    return title.includes(query) || url.includes(query);
}

function matchesFilters(link: Link, filters: Filters): boolean {
    if (!matchesStatus(link, filters.status)) {
        return false;
    }
    if (!matchesType(link, filters.type)) {
        return false;
    }
    if (!matchesLength(link, filters.length)) {
        return false;
    }
    return matchesSearch(link, filters.search);
}

function filterLinks(links: Link[], filters: Filters): Link[] {
    const result: Link[] = [];

    for (const link of links) {
        if (matchesFilters(link, filters)) {
            result.push(link);
        }
    }

    // newest first
    result.sort((a, b) => b.CreatedAt.localeCompare(a.CreatedAt));
    return result;
}

// ---------- grouping and stats ----------

function groupByMonth(links: Link[]): MonthGroup[] {
    const groups: MonthGroup[] = [];

    for (const link of links) {
        const label = monthLabel(link.CreatedAt);
        const lastGroup = groups[groups.length - 1];

        if (lastGroup && lastGroup.label === label) {
            lastGroup.links.push(link);
        } else {
            groups.push({ label: label, links: [link] });
        }
    }

    return groups;
}

function getTypes(links: Link[]): string[] {
    const types: string[] = [];

    for (const link of links) {
        if (link.Type && !types.includes(link.Type)) {
            types.push(link.Type);
        }
    }

    return types.sort();
}

function getStats(links: Link[]) {
    const weekAgo = Date.now() - 7 * 24 * 60 * 60 * 1000;
    let unreadCount = 0;
    let unreadMinutes = 0;
    let readThisWeek = 0;

    for (const link of links) {
        if (link.ReadAt === null) {
            unreadCount += 1;
            unreadMinutes += readingMinutes(link.EstimatedSecs) ?? 0;
        } else if (new Date(link.ReadAt).getTime() >= weekAgo) {
            readThisWeek += 1;
        }
    }

    return { unreadCount, unreadMinutes, readThisWeek };
}

function getNote(
    loading: boolean,
    error: string | null,
    totalLinks: number,
    shownLinks: number,
): string | null {
    if (loading) {
        return "loading…";
    }
    if (error) {
        return `couldn't load links: ${error}`;
    }
    if (totalLinks === 0) {
        return "nothing saved yet. save a link from the extension.";
    }
    if (shownLinks === 0) {
        return "nothing matches.";
    }
    return null;
}

// true if the person is already typing somewhere, so "/" should type a slash
function isTypingInField(target: EventTarget | null): boolean {
    if (!(target instanceof HTMLElement)) {
        return false;
    }
    if (target.isContentEditable) {
        return true;
    }

    const tag = target.tagName;
    return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT";
}

// ---------- page ----------

export function Library() {
    const [links, setLinks] = useState<Link[]>([]);
    const [loading, setLoading] = useState(true);
    const [error, setError] = useState<string | null>(null);
    const [filters, setFilters] = useState<Filters>(defaultFilters);

    useEffect(() => {
        async function load() {
            try {
                const data = await fetchLinks();
                setLinks(data);
            } catch (err) {
                setError(err instanceof Error ? err.message : String(err));
            } finally {
                setLoading(false);
            }
        }

        load();
    }, []);

    const shownLinks = filterLinks(links, filters);
    const groups = groupByMonth(shownLinks);
    const types = getTypes(links);
    const stats = getStats(links);
    const note = getNote(loading, error, links.length, shownLinks.length);

    return (
        <div className="page">
            <Header />

            <main className="main">
                <h1 className="title">library</h1>

                <FilterBar
                    filters={filters}
                    types={types}
                    onChange={setFilters}
                />

                {note && <p className="note">{note}</p>}

                {groups.map((group) => (
                    <section key={group.label} className="group">
                        <h2 className="group-label">{group.label}</h2>
                        <div className="list">
                            {group.links.map((link) => (
                                <LinkRow key={link.ID} link={link} />
                            ))}
                        </div>
                    </section>
                ))}
            </main>

            <footer className="footer">
                {stats.unreadCount} unread · ~
                {formatDuration(stats.unreadMinutes)} to finish ·{" "}
                {stats.readThisWeek} read this week
            </footer>
        </div>
    );
}

// ---------- pieces of the page ----------

function Header() {
    return (
        <header className="header">
            <a className="logo" href="/">
                <span className="logo-mark" aria-hidden="true" />
                margin
            </a>
            <nav className="nav" aria-label="Main">
                <a className="nav-link" href="/library" aria-current="page">
                    library
                </a>
                <a className="nav-link" href="/history">
                    history
                </a>
                <a className="nav-link" href="/settings">
                    settings
                </a>
            </nav>
        </header>
    );
}

type FilterBarProps = {
    filters: Filters;
    types: string[];
    onChange: (filters: Filters) => void;
};

function FilterBar({ filters, types, onChange }: FilterBarProps) {
    const statuses: Status[] = ["unread", "read", "all"];
    const searchRef = useRef<HTMLInputElement>(null);

    useEffect(() => {
        function handleKeyDown(e: KeyboardEvent) {
            if (e.key !== "/") {
                return;
            }
            if (isTypingInField(e.target)) {
                return;
            }

            e.preventDefault(); // don't type the "/" into the box
            searchRef.current?.focus();
        }

        window.addEventListener("keydown", handleKeyDown);
        return () => window.removeEventListener("keydown", handleKeyDown);
    }, []);

    function handleSearchKeyDown(e: React.KeyboardEvent<HTMLInputElement>) {
        if (e.key === "Escape") {
            e.currentTarget.blur();
        }
    }

    return (
        <>
            <label className="sr-only" htmlFor="search">
                Search
            </label>
            <div className="search-wrap">
                <input
                    ref={searchRef}
                    id="search"
                    className="search"
                    type="search"
                    placeholder="search titles and links"
                    value={filters.search}
                    onChange={(e) =>
                        onChange({ ...filters, search: e.target.value })
                    }
                    onKeyDown={handleSearchKeyDown}
                />
                <kbd className="kbd" aria-hidden="true">
                    /
                </kbd>
            </div>

            <div className="filters">
                <div className="pills" role="group" aria-label="Status">
                    {statuses.map((status) => (
                        <button
                            key={status}
                            type="button"
                            className="pill"
                            aria-pressed={filters.status === status}
                            onClick={() =>
                                onChange({ ...filters, status: status })
                            }
                        >
                            {status}
                        </button>
                    ))}
                </div>

                <div className="selects">
                    <label className="select">
                        type
                        <select
                            value={filters.type}
                            onChange={(e) => {
                                onChange({ ...filters, type: e.target.value });
                                e.target.blur(); // let go of the dropdown once chosen
                            }}
                        >
                            <option value="all">all</option>
                            {types.map((type) => (
                                <option key={type} value={type}>
                                    {type}
                                </option>
                            ))}
                        </select>
                    </label>

                    <label className="select">
                        length
                        <select
                            value={filters.length}
                            onChange={(e) => {
                                onChange({
                                    ...filters,
                                    length: e.target.value as Length,
                                });
                                e.target.blur(); // let go of the dropdown once chosen
                            }}
                        >
                            <option value="any">any</option>
                            <option value="short">under 5 min</option>
                            <option value="medium">5–15 min</option>
                            <option value="long">15+ min</option>
                        </select>
                    </label>
                </div>
            </div>
        </>
    );
}
