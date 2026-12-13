import type { Link } from "../lib/types";
import { readingMinutes, siteOf } from "../lib/format";

type PickRowProps = {
    link: Link;
};

export function PickRow({ link }: PickRowProps) {
    const minutesToRead = readingMinutes(link.estimatedSecs);

    return (
        <a
            href={link.url}
            target="_blank"
            rel="noreferrer"
            className="group -mx-2 flex flex-col gap-1 rounded-md px-2 py-2 transition-colors hover:bg-accent/7 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
        >
            <span className="flex items-baseline justify-between gap-4">
                <span className="text-row leading-snug font-medium transition-colors group-hover:text-accent">
                    {link.title || siteOf(link.url)}
                </span>
                <span className="font-mono text-xs whitespace-nowrap">
                    {minutesToRead !== null
                        ? `${minutesToRead} min`
                        : link.type}
                </span>
            </span>
            <span className="flex gap-1.5 font-mono text-xs text-muted">
                <span>{link.type}</span>
                {link.category && <span>· #{link.category}</span>}
                <span>· {siteOf(link.url)}</span>
            </span>
        </a>
    );
}
