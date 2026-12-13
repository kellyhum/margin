export type CurrentTab = {
    url: string;
    title: string;
};

// the tab you clicked the extension on. null if Chrome won't tell us (no activeTab yet)
export async function getCurrentTab(): Promise<CurrentTab | null> {
    const tabs = await chrome.tabs.query({ active: true, currentWindow: true });
    const tab = tabs[0];

    if (!tab || !tab.url) {
        return null;
    }

    return { url: tab.url, title: tab.title || tab.url };
}

export function isSaveable(url: string): boolean {
    return url.startsWith("http://") || url.startsWith("https://");
}
