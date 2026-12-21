import type { TokenStore } from "@margin/shared/lib/token";

const tokenKey = "marginToken";

// local, not sync: the token belongs to this device, so it shouldn't follow you to other computers
export const chromeTokenStore: TokenStore = {
    get: async () => {
        const items = await chrome.storage.local.get(tokenKey);
        const token = items[tokenKey];
        if (typeof token !== "string") {
            return null;
        }

        return token;
    },
    set: async (token) => {
        await chrome.storage.local.set({ [tokenKey]: token });
    },
    clear: async () => {
        await chrome.storage.local.remove(tokenKey);
    },
};
