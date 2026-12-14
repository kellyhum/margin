import type { Link } from "@margin/shared/lib/types";
import { readingMinutes, shortDate, siteOf } from "@margin/shared/lib/format";

type LinkRowProps = {
    link: Link;
};

export function LinkRow({ link }: LinkRowProps) {
    const minutes = readingMinutes(link.estimatedSecs);

    return (
        <a
            href={link.url}
            target="_blank"
            rel="noreferrer"
            className="group -mx-2 grid grid-cols-1 items-baseline gap-0.5 rounded-md px-2 py-1.5 transition-colors hover:bg-accent/7 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent sm:grid-cols-[minmax(0,1fr)_auto] sm:gap-4"
        >
            <span className="text-row leading-snug transition-colors group-hover:text-accent">
                {link.title || siteOf(link.url)}
                {link.finishedAt && (
                    <span className="font-mono text-xs text-muted">
                        {" "}
                        · read
                    </span>
                )}
            </span>

            <span className="flex gap-3.5 font-mono text-xs whitespace-nowrap text-muted">
                {link.category && <span>#{link.category}</span>}
                <span className="sm:min-w-11 sm:text-right">
                    {minutes !== null ? `${minutes}m` : link.type}
                </span>
                <span className="sm:min-w-11 sm:text-right">
                    {shortDate(link.createdAt)}
                </span>
                <span
                    aria-hidden="true"
                    className="hidden -translate-x-1 text-accent opacity-0 transition group-hover:translate-x-0 group-hover:opacity-100 sm:inline"
                >
                    →
                </span>
            </span>
        </a>
    );
}
