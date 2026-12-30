export function readingMinutes(estimatedSecs: number): number | null {
    if (estimatedSecs <= 0) {
        return null;
    }

    return Math.ceil(estimatedSecs / 60);
}

// e.g. "blog.example.dev"
export function siteOf(url: string): string {
    let hostname: string;

    try {
        hostname = new URL(url).hostname;
    } catch {
        return url;
    }

    if (hostname.startsWith("www.")) {
        return hostname.slice(4);
    }

    return hostname;
}

// e.g. "november 2026"
export function monthLabel(isoDate: string): string {
    const date = new Date(isoDate);
    const label = date.toLocaleDateString("en-US", {
        month: "long",
        year: "numeric",
    });

    return label.toLowerCase();
}

// e.g. "nov 28"
export function shortDate(isoDate: string): string {
    const date = new Date(isoDate);
    const label = date.toLocaleDateString("en-US", {
        month: "short",
        day: "numeric",
    });

    return label.toLowerCase();
}

// e.g. "nov 28, 8:41 pm"
export function shortDateTime(isoDate: string): string {
    const date = new Date(isoDate);
    const label = date.toLocaleString("en-US", {
        month: "short",
        day: "numeric",
        hour: "numeric",
        minute: "2-digit",
    });

    return label.toLowerCase();
}

// e.g. 45 → "45 min"
export function formatDuration(minutes: number): string {
    if (minutes < 60) {
        return `${minutes} min`;
    }

    const hours = Math.round(minutes / 60);
    return `${hours} h`;
}
