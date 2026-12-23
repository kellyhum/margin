export type Link = {
    id: number;
    url: string;
    title: string;
    type: string;
    wordCount: number;
    category: string | null; // "learn" | "fun" | "work" | "someday"
    finishedAt: string | null;
    timeSpentSecs: number;
    estimatedSecs: number;
    createdAt: string;
};

export type EventType = "started" | "skipped" | "finished";

export type Device = {
    id: number;
    name: string;
    createdAt: string;
    isCurrent: boolean; // true = the device making the request (this one)
};

// keys match the json tags on eventRequest in the backend
export type ReadEvent = {
    id: string;
    linkId: number;
    type: EventType;
    occurredAt: string;
};
