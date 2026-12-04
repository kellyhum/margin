import type { Link } from "./types";

export async function fetchLinks(): Promise<Link[]> {
    const res = await fetch("/api/links");
    if (!res.ok) {
        throw new Error(`GET /api/links failed with ${res.status}`);
    }

    return res.json();
}
