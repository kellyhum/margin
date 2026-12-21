import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "./index.css";
import App from "./App";
import { onTokenCleared } from "@margin/shared/lib/token";

onTokenCleared(() => window.location.replace("/welcome"));

createRoot(document.getElementById("root")!).render(
    <StrictMode>
        <App />
    </StrictMode>,
);
