// the website keeps the token in localStorage (the default below).
// the extension swaps in chrome.storage because its background script has no localStorage
export type TokenStore = {
    get: () => Promise<string | null>;
    set: (token: string) => Promise<void>;
    clear: () => Promise<void>;
};

const tokenKey = "marginToken";

// sync so the website can check it before rendering a page
export function readLocalToken(): string | null {
    try {
        return localStorage.getItem(tokenKey);
    } catch (err) {
        console.warn("could not read token", err);
        return null;
    }
}

let store: TokenStore = {
    get: async () => readLocalToken(),
    set: async (token) => {
        localStorage.setItem(tokenKey, token);
    },
    clear: async () => {
        localStorage.removeItem(tokenKey);
    },
};

let tokenClearedListener: (() => void) | null = null;

export function setTokenStore(newStore: TokenStore) {
    store = newStore;
}

// what to do once the token is cleared: the website redirects to /welcome, the popup shows the welcome form
export function onTokenCleared(listener: () => void) {
    tokenClearedListener = listener;
}

export function getToken(): Promise<string | null> {
    return store.get();
}

export function saveToken(token: string): Promise<void> {
    return store.set(token);
}

export async function clearToken() {
    await store.clear();
    tokenClearedListener?.();
}
