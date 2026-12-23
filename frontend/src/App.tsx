import { useEffect } from "react";
import { Library } from "./pages/Library";
import { History } from "./pages/History";
import { Pick } from "./pages/Pick";
import { NotFound } from "./pages/NotFound";
import { Welcome } from "./pages/Welcome";
import { Settings } from "./pages/Settings";
import { sendOutboxToServer } from "@margin/shared/lib/outbox";
import { readLocalToken } from "@margin/shared/lib/token";

export default function App() {
    const path = window.location.pathname;

    useEffect(() => {
        sendOutboxToServer();

        function backOnline() {
            sendOutboxToServer();
        }

        function backToTab() {
            if (document.visibilityState === "visible") {
                sendOutboxToServer();
            }
        }

        window.addEventListener("online", backOnline);
        document.addEventListener("visibilitychange", backToTab);
        const timer = setInterval(sendOutboxToServer, 60000);

        return () => {
            window.removeEventListener("online", backOnline);
            document.removeEventListener("visibilitychange", backOnline);
            clearInterval(timer);
        };
    }, []);

    // no token = this device has no library yet, so every page sends you to the welcome page
    const hasToken = readLocalToken() !== null;
    if (path === "/welcome") {
        if (hasToken) {
            window.location.replace("/");
            return null;
        }
        return <Welcome />;
    }
    if (!hasToken) {
        window.location.replace("/welcome");
        return null;
    }

    if (path === "/") {
        return <Pick />;
    }
    if (path === "/library") {
        return <Library />;
    }

    if (path === "/history") {
        return <History />;
    }

    if (path === "/settings") {
        return <Settings />;
    }

    return <NotFound />;
}
