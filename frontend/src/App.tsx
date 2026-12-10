import { Library } from "./pages/Library";
import { Pick } from "./pages/Pick";

// picks the page from the url. swap for a router (e.g. react-router) once there are more pages
export default function App() {
    const path = window.location.pathname;

    if (path === "/library") {
        return <Library />;
    }

    return <Pick />;
}
