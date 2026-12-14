import { useEffect, useRef, useState } from "react";
import type { Link } from "@margin/shared/lib/types";
import { fetchLinks } from "@margin/shared/lib/api";
import { getErrorMessage } from "@margin/shared/lib/errors";
import {
    formatDuration,
    monthLabel,
    readingMinutes,
} from "@margin/shared/lib/format";
import { LinkRow } from "../components/LinkRow";
import { Select } from "../components/Select";
import { Header } from "../components/Header";
import { pillClass } from "@margin/shared/lib/pillClass";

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
        return link.finishedAt === null;
    }
    if (status === "read") {
        return link.finishedAt !== null;
    }
    return true;
}

function matchesType(link: Link, type: string): boolean {
    if (type === "all") {
        return true;
    }
    return link.type === type;
}

function matchesLength(link: Link, length: Length): boolean {
    if (length === "any") {
        return true;
    }

    const minutes = readingMinutes(link.estimatedSecs);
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

    const title = link.title.toLowerCase();
    const url = link.url.toLowerCase();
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
    result.sort((a, b) => b.createdAt.localeCompare(a.createdAt));
    return result;
}

// ---------- grouping and stats ----------

function groupByMonth(links: Link[]): MonthGroup[] {
    const groups: MonthGroup[] = [];

    for (const link of links) {
        const label = monthLabel(link.createdAt);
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
        if (link.type && !types.includes(link.type)) {
            types.push(link.type);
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
        if (link.finishedAt === null) {
            unreadCount += 1;
            unreadMinutes += readingMinutes(link.estimatedSecs) ?? 0;
        } else if (new Date(link.finishedAt).getTime() >= weekAgo) {
            readThisWeek += 1;
        }
    }

    return { unreadCount, unreadMinutes, readThisWeek };
}

function getStatusMsg(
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
                setError(getErrorMessage(err));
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
    const statusMsg = getStatusMsg(
        loading,
        error,
        links.length,
        shownLinks.length,
    );

    return (
        <div className="mx-auto flex max-w-170 flex-col gap-8 px-6 py-12">
            <Header current="library" />

            <main className="flex flex-col gap-4">
                <h1 className="text-title font-medium tracking-tight">
                    library
                </h1>

                <FilterBar
                    filters={filters}
                    types={types}
                    onChange={setFilters}
                />

                {statusMsg && (
                    <p className="mt-4 font-mono text-xs text-muted">
                        {statusMsg}
                    </p>
                )}

                {groups.map((group) => (
                    <section
                        key={group.label}
                        className="mt-4 flex flex-col gap-1"
                    >
                        <h2 className="border-b border-line pb-1.5 font-mono text-xs font-normal text-muted">
                            {group.label}
                        </h2>
                        <div className="flex flex-col">
                            {group.links.map((link) => (
                                <LinkRow key={link.id} link={link} />
                            ))}
                        </div>
                    </section>
                ))}
            </main>

            <footer className="border-t border-line pt-4 font-mono text-xs text-muted">
                {stats.unreadCount} unread · ~
                {formatDuration(stats.unreadMinutes)} to finish ·{" "}
                {stats.readThisWeek} read this week
            </footer>
        </div>
    );
}

// ---------- pieces of the page ----------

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
            <div className="group flex items-center gap-2 border-b border-neutral-300 focus-within:border-accent">
                <input
                    ref={searchRef}
                    id="search"
                    className="h-10 min-w-0 flex-1 bg-transparent font-mono text-sm outline-none placeholder:text-muted"
                    type="search"
                    placeholder="search titles and links"
                    value={filters.search}
                    onChange={(e) =>
                        onChange({ ...filters, search: e.target.value })
                    }
                    onKeyDown={handleSearchKeyDown}
                />
                <kbd
                    className="inline-flex h-6 min-w-6 items-center justify-center rounded-md border border-b-2 border-neutral-300 bg-neutral-50 px-1.5 font-mono text-xs leading-none text-ink transition-opacity group-focus-within:opacity-0"
                    aria-hidden="true"
                >
                    /
                </kbd>
            </div>

            <div className="flex flex-wrap items-center justify-between gap-3 font-mono text-xs text-muted">
                <div className="flex gap-1" role="group" aria-label="Status">
                    {statuses.map((status) => (
                        <button
                            key={status}
                            type="button"
                            className={pillClass(filters.status === status)}
                            aria-pressed={filters.status === status}
                            onClick={() =>
                                onChange({ ...filters, status: status })
                            }
                        >
                            {status}
                        </button>
                    ))}
                </div>

                <div className="flex gap-4">
                    <Select
                        label="type"
                        value={filters.type}
                        onChange={(value) =>
                            onChange({ ...filters, type: value })
                        }
                    >
                        <option value="all">all</option>
                        {types.map((type) => (
                            <option key={type} value={type}>
                                {type}
                            </option>
                        ))}
                    </Select>

                    <Select
                        label="length"
                        value={filters.length}
                        onChange={(value) =>
                            onChange({ ...filters, length: value as Length })
                        }
                    >
                        <option value="any">any</option>
                        <option value="short">under 5 min</option>
                        <option value="medium">5–15 min</option>
                        <option value="long">15+ min</option>
                    </Select>
                </div>
            </div>
        </>
    );
}
