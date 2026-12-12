import { useEffect } from "react";
import { Library } from "./pages/Library";
import { Pick } from "./pages/Pick";
import { sendOutboxToServer } from "./lib/outbox";

// picks the page from the url. swap for a router (e.g. react-router) once there are more pages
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

    if (path === "/library") {
        return <Library />;
    }

    return <Pick />;
}
