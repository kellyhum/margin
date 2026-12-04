import type { Link } from "../lib/types";
import { readingMinutes, shortDate, siteOf } from "../lib/format";

type LinkRowProps = {
    link: Link;
};

export function LinkRow({ link }: LinkRowProps) {
    const minutes = readingMinutes(link.EstimatedSecs);

    return (
        <a className="row" href={link.Url} target="_blank" rel="noreferrer">
            <span className="row-title">
                {link.Title || siteOf(link.Url)}
                {link.ReadAt && <span className="row-read"> · read</span>}
            </span>
            <span className="row-meta">
                {link.Category && <span>#{link.Category}</span>}
                <span className="row-num">
                    {minutes !== null ? `${minutes}m` : link.Type}
                </span>
                <span className="row-num">{shortDate(link.CreatedAt)}</span>
                <span className="row-arrow" aria-hidden="true">
                    →
                </span>
            </span>
        </a>
    );
}
