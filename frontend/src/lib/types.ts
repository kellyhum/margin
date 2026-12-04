export type Link = {
    ID: number;
    Url: string;
    Title: string;
    Type: string;
    WordCount: number;
    Category?: string; // "learn" | "fun" | "work" | "someday"
    ReadAt: string | null;
    TimeSpentSecs: number;
    EstimatedSecs: number;
    CreatedAt: string;
};
