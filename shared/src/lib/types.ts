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
    id: string; // a uuid
    name: string;
    createdAt: string;
};

// the server only keeps a hash of the email, so it can't send the address back
export type RecoveryEmail = {
    setAt: string | null; // null = no recovery email
    deviceName: string; // the device that set it
    confirmedAt: string | null; // null = not confirmed yet
};

// keys match the json tags on eventRequest in the backend
export type ReadEvent = {
    id: string;
    linkId: number;
    type: EventType;
    occurredAt: string;
};
