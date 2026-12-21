import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "@fontsource/inter/400.css";
import "@fontsource/inter/500.css";
import "@fontsource/ibm-plex-mono/400.css";
import "@fontsource/ibm-plex-mono/500.css";
import "./index.css";
import { Popup } from "./Popup";
import { setTokenStore } from "@margin/shared/lib/token";
import { chromeTokenStore } from "./lib/token";

setTokenStore(chromeTokenStore);

createRoot(document.getElementById("root")!).render(
    <StrictMode>
        <Popup />
    </StrictMode>,
);
