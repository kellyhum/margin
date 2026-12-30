# architecture

> problem statement, user workflow, components

### problem

- my bookmarks bar has turned into a collection of "things that i want to read" rather than "things that i actually use and need to come back to frequently"
    - this meant that i now have a huge, _slightly overwhelming_ list of links that i _haven't read_
        - these links are also oftentimes _unrelated_ - e.g. when you go down a rabbithole and bounce between tech/career/life/etc, so one bookmark might be related to inference engineering and the next could be a blog post on how to stay in touch with long-distance friends
- i've been feeling like i need to be more productive with my downtime, rather than scrolling x/instagram/etc all the time. however, my downtime isn't in hourly chunks, but rather intervals of 5-10-20-30 minute chunks
- man i miss reading. long-form specifically, because it's been a few months since i've finished a book. or slowed down to read a substack

in summary, the core issue is that: saving a link doesn't mean i'll actually go back and read it, and while it's easy to find a time to read it, often times this is only 5-10-20 minutes

### primary solution goals

- make link saving very fast and low-friction -> <2 clicks
- "i have N min" -> get one link (or a few) that fits that time
- automatically sort what's objective (type, length, site) and ask one tap for what's personal (why i saved it)
- nothing gets deleted. the pile shrinks because i actually read it
- no auth required. personal preference but i already have too many account logins -> device keys + a recovery email
- upcoming picks work offline

### user workflows

- save links
    - laptop: chrome extension popup, or alt+shift+s to save the current tab, or cmd+v a link into the popup
    - iphone: share -> shortcut (iphones don't let web apps appear in the share sheet)
    - backend fetches the page, detects type (article/video/thread/pdf) and estimates minutes
    - one tap for a reason: learn / fun / work / someday (skip = someday)
- pick something to read
    - choose a time (5m / 10m / 25m / 1h), optionally "something light"
    - get one pick, or a few that fill the time ("24 of 25 min")
    - read / another (swap it) / done
- mark as read
    - done logs time spent -> stays in history, and recalibrates future estimates
- browse library
    - search first, then filters (type, reason, length, read/unread)
    - grouped by month, one row per link
    - read history, newest first
- link another device
    - scan a qr code or type a short code from a device that's already linked
- read offline
    - next ~20 picks are saved on the device; actions sync when back online

### architecture decisions

- time tracking (reading start/end time). context: atp in time, the link struct only has readat and createdat, no start time hence why i'm thinking about this problem rn
    - have the link struct in the db track starttime + endtime (curr only tracks endtime (readat))
        - easy to track across multiple devices bc saves to 1 central place
        - bc needs server u can't access it offline
            - but there's probably a workaround?
    - only frontend tracks time -> sends to backend once "done" is clicked
        - can't track across multiple devices b/c mac doesn't have access to the iphone starttime
        - but offline access bc storing in frontend and only push to backend when needed
    - outbox pattern? like the one used in messaging (used in intern project before)
        - essentially like have the link struct in the db track start/end time
        - to solve the offline access problem u could have an outbox where
            - if u mark a link as start/end -> it pushes a row to the outbox table
            - when ur back online the table pushes -> server
        - multidevice still works bc its still one source of truth (server)

- database setup
    - started with sqlite bc single file on disk/its a local app -> no config is needed
    - want to migrate to postgres b/c of the client/server db -> already handles concurrent writes from multiple connections, read/write, db specific authentication/security, etc
        - also more data type enforcement (e.g. sqlite lets u put an int into a string col)
    - for the local environment could keep sqlite and have postgres for prod -> only issue is that could have mismatches in postgres specific features
    - or could use postgres with docker locally + postgres supabase for prod -> would just have to docker compose to run the db setup locally
    - or could just use two databases in supabase for local + prod -> wouldn't be able to connect without wifi + accidental deletions could wipe actual data if sharing the same table (it shouldn't tho)
    - chose 2 bc consistency across local/prod + can run without wifi

### proposed tech stack

- react/ts (frontend)
- go (api, fetching/extracting pages, picker, device keys)
- sqlite

### mvp

- v0
    - save/retrieve links + type and minute estimates (v0.1)
    - "i have N min" picker with another/done (v0.2)
    - reading status + read history (v0.3)
- v1
    - chrome extension: popup, reasons, keyboard shortcuts
    - phone web app + android share + linking devices by qr code
    - offline picks
- v2
    - iphone shortcut + setup guide
    - library search and filters
    - estimates that learn your speed, "fill my time" mode
    - youtube/pdf support, import from bookmarks/pocket
    - raycast save, email rollup (maybe)

### more detailed architecture

- backend/
    - `POST /api/links` -> send link to db
    - `POST /api/links/{link_id}/done`
    - `GET /api/choose?min=X` -> chooses a link based on the time (query string filtering the api call)
    - `GET /api/links` -> list out links for library, has pagination too
- extension/
    - smth manifest.json (look into this later)
- frontend/
    - library
    - history
    - settings
    - iphone share link

### recovery email

> u already use margin but lost every signed in device -> type the email linked to ur library -> get a one-time link -> back in

- pieces
    - piece 1: add a recovery email (not confirmed yet)
        - settings page: recovery email input
        - users table: hmac of the email, when it was set, which device set it, when it was confirmed (empty for now)
        - helper checks active devices: 1 device = store it, 2+ = store nothing and say "needs approval from another device"
        - if a device was removed in the last day, store nothing and say when they can add one (stops a stolen device from removing the others + adding its own email right away)
        - done when: 1 device saves an unconfirmed email, 2 devices shows the approval message
    - piece 2: confirm it with an email link
        - send a one-time link to the address (logged locally until deploy)
        - the link opens a page with a confirm button -> marks the email confirmed
        - done when: click the logged link -> settings shows the email as confirmed
    - piece 3: approve it from another device (2+ devices)
        - new table for waiting requests. keeps the real email so the popup can show it, deleted once approved or expired
        - popup on the other devices: "<device name> wants to add <recovery email>" + approve button
        - approving sends the confirm link from piece 2
        - done when: add on device a -> approve on device b -> confirm link shows up in the log
    - piece 4: ask for a recovery link
        - welcome page: "recover with email" + email input
        - new endpoint (rate limited): hmac the typed email, only match confirmed emails, send a one-time link that expires in minutes
        - always says "check your email", whether it matched or not
        - done when: known + unknown emails get the same message, only the known one logs a link
    - piece 5: open the link -> new device
        - the link opens a page with a device name input + button (email scanners open links, so opening it can't use it up)
        - button -> uses up the link, makes a new device, gives that browser a token
        - done when: a browser with no token gets back into the same library, and the link fails the second time
    - piece 6: notify every device
        - banner the next time each device opens margin, e.g. "recovery email added by <device name>"
        - done when: add an email on device a -> banner shows on device b
    - piece 7: change or remove the email
        - confirm with the current email first (type it again, since only the hmac is stored)
        - notifies every device (piece 6)
        - allow signing out of ur only device once there's a confirmed email + update the settings text
        - done when: change it, remove it, and sign out of the only device
