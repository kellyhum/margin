import { NewDeviceLanding } from "@margin/shared/components/NewDeviceLanding";
import { Header } from "../components/Header";

export function Welcome() {
    // the token isn't saved anywhere yet
    function goToPick() {
        window.location.replace("/");
    }

    return (
        <div className="mx-auto flex max-w-170 flex-col gap-8 px-6 py-12">
            <Header />

            <main className="flex flex-col gap-6">
                <div className="flex flex-col gap-3">
                    <h1 className="text-title font-medium tracking-tight">
                        welcome to margin
                    </h1>
                    <p className="max-w-md text-row leading-relaxed text-ink/80">
                        a reading queue that picks what fits your free time. no
                        account or password: this device gets its own key.
                    </p>
                </div>

                <NewDeviceLanding onStarted={goToPick} />
            </main>
        </div>
    );
}
