import { saveLink } from "@margin/shared/lib/api";
import { setTokenStore } from "@margin/shared/lib/token";
import { isSaveable } from "./lib/tab";
import { chromeTokenStore } from "./lib/token";

// background script doesnt have localStorage -> store token in chrome.storage
setTokenStore(chromeTokenStore);

const badgeTime = 2000;

const savedColor = "#2f5d3a";
const unreadableColor = "#707070";
const failedColor = "#111111";

// tab id -> the timer that clears that tab's badge
const badgeTimers = new Map<number, ReturnType<typeof setTimeout>>();

async function isTabOpen(tabId: number): Promise<boolean> {
    try {
        await chrome.tabs.get(tabId);
        return true;
    } catch {
        return false;
    }
}

async function showBadge(tabId: number, text: string, color: string) {
    if (!(await isTabOpen(tabId))) {
        return;
    }

    chrome.action.setBadgeBackgroundColor({ tabId: tabId, color: color });
    chrome.action.setBadgeText({ tabId: tabId, text: text });

    clearTimeout(badgeTimers.get(tabId));
    const timer = setTimeout(() => {
        badgeTimers.delete(tabId);
        chrome.action.setBadgeText({ tabId: tabId, text: "" });
    }, badgeTime);
    badgeTimers.set(tabId, timer);
}

// stop timer from clearing a x-ed tab
chrome.tabs.onRemoved.addListener((tabId) => {
    clearTimeout(badgeTimers.get(tabId));
    badgeTimers.delete(tabId);
});

async function savePage(tab: chrome.tabs.Tab) {
    if (tab.id === undefined) {
        return;
    }

    if (tab.url === undefined || !isSaveable(tab.url)) {
        showBadge(tab.id, "!", failedColor);
        return;
    }

    try {
        const result = await saveLink(tab.url);

        if (result === "saved") {
            showBadge(tab.id, "✓", savedColor);
        } else if (result === "duplicate") {
            showBadge(tab.id, "✓", unreadableColor);
        } else if (result === "unreadable") {
            showBadge(tab.id, "?", unreadableColor);
        }
    } catch (err) {
        console.warn("could not save page", err);
        showBadge(tab.id, "!", failedColor);
    }
}

// registered at the top level so chrome finds it when it wakes the script up
chrome.commands.onCommand.addListener((command, tab) => {
    if (command !== "save-page") {
        return;
    }
    if (tab === undefined) {
        return;
    }

    savePage(tab);
});
