import { useEffect, useState } from "react";
import type { Link } from "@margin/shared/lib/types";
import { fetchLinks } from "@margin/shared/lib/api";
import { getErrorMessage } from "@margin/shared/lib/errors";
import {
    formatDuration,
    monthLabel,
    readingMinutes,
    shortDate,
    siteOf,
} from "@margin/shared/lib/format";
import { Header } from "../components/Header";

type MonthGroup = {
    label: string;
    links: Link[];
};

// ---------- helpers ----------

// e.g. 610 → 11. null = no time was tracked (marked done without opening it)
function spentMinutes(timeSpentSecs: number): number | null {
    if (timeSpentSecs <= 0) {
        return null;
    }

    return Math.ceil(timeSpentSecs / 60);
}

// only finished links, newest finish first
function getFinishedLinks(links: Link[]): Link[] {
    const finished: Link[] = [];

    for (const link of links) {
        if (link.finishedAt !== null) {
            finished.push(link);
        }
    }

    finished.sort((a, b) => {
        const aFinished = a.finishedAt ?? "";
        const bFinished = b.finishedAt ?? "";
        return bFinished.localeCompare(aFinished);
    });

    return finished;
}

function groupByFinishedMonth(links: Link[]): MonthGroup[] {
    const groups: MonthGroup[] = [];

    for (const link of links) {
        if (link.finishedAt === null) {
            continue;
        }

        const label = monthLabel(link.finishedAt);
        const lastGroup = groups[groups.length - 1];

        if (lastGroup && lastGroup.label === label) {
            lastGroup.links.push(link);
        } else {
            groups.push({ label: label, links: [link] });
        }
    }

    return groups;
}

function getStats(finishedLinks: Link[]) {
    const weekAgo = Date.now() - 7 * 24 * 60 * 60 * 1000;
    let totalMinutes = 0;
    let finishedThisWeek = 0;

    for (const link of finishedLinks) {
        const minutes = spentMinutes(link.timeSpentSecs);
        if (minutes !== null) {
            totalMinutes += minutes;
        }

        if (link.finishedAt === null) {
            continue;
        }
        if (new Date(link.finishedAt).getTime() >= weekAgo) {
            finishedThisWeek += 1;
        }
    }

    return { totalMinutes, finishedThisWeek };
}

function getStatusMsg(
    loading: boolean,
    error: string | null,
    finishedCount: number,
): string | null {
    if (loading) {
        return "loading…";
    }
    if (error) {
        return `couldn't load history: ${error}`;
    }
    if (finishedCount === 0) {
        return "nothing finished yet. pick something to read.";
    }
    return null;
}

// ---------- page ----------

export function History() {
    const [links, setLinks] = useState<Link[]>([]);
    const [loading, setLoading] = useState(true);
    const [error, setError] = useState<string | null>(null);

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

    const finishedLinks = getFinishedLinks(links);
    const groups = groupByFinishedMonth(finishedLinks);
    const stats = getStats(finishedLinks);
    const statusMsg = getStatusMsg(loading, error, finishedLinks.length);

    return (
        <div className="mx-auto flex max-w-170 flex-col gap-8 px-6 py-12">
            <Header current="history" />

            <main className="flex flex-col gap-4">
                <h1 className="text-title font-medium tracking-tight">
                    history
                </h1>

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
                        <h2 className="flex justify-between border-b border-line pb-1.5 font-mono text-xs font-normal text-muted">
                            <span>{group.label}</span>
                            <span>{group.links.length} finished</span>
                        </h2>
                        <div className="flex flex-col">
                            {group.links.map((link) => (
                                <HistoryRow key={link.id} link={link} />
                            ))}
                        </div>
                    </section>
                ))}
            </main>

            {finishedLinks.length > 0 && (
                <footer className="border-t border-line pt-4 font-mono text-xs text-muted">
                    {finishedLinks.length} finished · ~
                    {formatDuration(stats.totalMinutes)} reading ·{" "}
                    {stats.finishedThisWeek} this week
                </footer>
            )}
        </div>
    );
}

// ---------- pieces of the page ----------

type HistoryRowProps = {
    link: Link;
};

// title on the left; time spent, estimate and finish date on the right
function HistoryRow({ link }: HistoryRowProps) {
    const spent = spentMinutes(link.timeSpentSecs);
    const estimated = readingMinutes(link.estimatedSecs);

    let spentLabel = "–";
    if (spent !== null) {
        spentLabel = `${spent}m`;
    }

    let estimatedLabel = "";
    if (estimated !== null) {
        estimatedLabel = `est ${estimated}m`;
    }

    let finishedLabel = "";
    if (link.finishedAt !== null) {
        finishedLabel = shortDate(link.finishedAt);
    }

    return (
        <a
            href={link.url}
            target="_blank"
            rel="noreferrer"
            className="group -mx-2 grid grid-cols-1 items-baseline gap-0.5 rounded-md px-2 py-1.5 transition-colors hover:bg-accent/7 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent sm:grid-cols-[minmax(0,1fr)_auto] sm:gap-4"
        >
            <span className="text-row leading-snug transition-colors group-hover:text-accent">
                {link.title || siteOf(link.url)}
            </span>

            <span className="flex gap-3.5 font-mono text-xs whitespace-nowrap text-muted">
                <span className="text-ink sm:min-w-9 sm:text-right">
                    {spentLabel}
                </span>
                <span className="sm:min-w-14 sm:text-right">
                    {estimatedLabel}
                </span>
                <span className="sm:min-w-11 sm:text-right">
                    {finishedLabel}
                </span>
            </span>
        </a>
    );
}
