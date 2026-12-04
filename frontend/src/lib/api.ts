import type { Link } from "./types";
import { sampleLinks } from "./sampleLinks";

// flip to false once GET /api/links exists on the backend.
const USE_SAMPLE_DATA = true;

export async function fetchLinks(): Promise<Link[]> {
    if (USE_SAMPLE_DATA) return sampleLinks;

    const res = await fetch("/api/links");
    if (!res.ok) {
        throw new Error(`GET /api/links failed with ${res.status}`);
    }

    return res.json();
}
