# ADR 0013: The phone as an installed web app, with no service in between

**Status:** accepted · **Date:** 2026-12-19 · **Supersedes:** nothing. It
builds on pairing (`internal/brain/pair`) and the tunnel
(`internal/brain/tunnel`).

## The request

Plan item 11 of 1.7: the phone companion as an app a person installs, over
the pairing that exists: a place on the home screen, notices, the phone's
microphone, a photo into the conversation, in the home network; and, for
outside the home, a free way that is safe, or none.

## What stood in the way

A browser installs a web app, and gives it a worker and notices, only from
an address whose certificate it trusts. A certificate a person only clicked
past is not trusted for that: the page opens, the worker does not register.
The computer has no name on the internet, so no public authority issues it
a certificate, and the program has no account or server of ours to issue
one through.

## The options

1. **A native app.** Two stores, two code bases, review and fees, and a
   signing identity. Not in reach of 1.7, and it adds a party.
2. **A public name and a public certificate** (a DNS name of ours per
   install, or a tunnel service such as Tailscale Serve or a Cloudflare
   tunnel). Each puts a service between the phone and the computer, needs
   an account with it, and the two tunnel services decrypt or see the
   traffic's metadata. Tailscale Serve is free for personal use and gives a
   trusted name inside a private network; it could not be tested here
   without creating an account, so it is noted, not built.
3. **The computer vouches for itself, for a home only.** It makes its own
   authority, the phone installs that authority's certificate once, and
   every certificate the computer later needs is issued under it.
4. **Stay a page in the browser.** Works today; no home screen, no notices.

## The decision

Option 3, opted into in the window at the computer, with option 4 as what a
person has until then.

- The authority's certificate carries critical name constraints
  (RFC 5280, 4.2.1.10): it may vouch only for private address ranges
  (10/8, 172.16/12, 192.168/16, 169.254/16, 100.64/10, fc00::/7, fe80::/10,
  loopback) and for `localhost` and names ending in `.local`. Not for the
  computer's bare name: a permitted name permits everything under it, and
  a computer called `dev` would make an authority for every `.dev` site.
  It carries the server usage only, and its limits for mail and page
  addresses name this computer alone.
  A verifier that honours the constraints (Chrome's own, Go's) does not
  believe it for any site on the internet. What a stolen key can still do
  is be, without a warning, any device at a private address or a `.local`
  name to a phone that trusts it: the router's page, a NAS. That is more
  than a click-through certificate allowed, and it is why the key is
  sealed with the brain (below) and why this is opt-in.
- The limit is enforced by whatever checks the certificate. Android's
  platform verifier reads a trust anchor's constraints differently from
  Chrome's own, and an app that chooses to trust user certificates and
  uses it may not apply them. Since Android 7 apps do not trust user
  certificates unless they opt in. The guide says this.
- It is made only by `POST /api/pair/app`, which only the program's own
  window may call. Its key, and the key of each certificate made under
  it, are sealed with the brain when the brain is sealed
  (`vault.WriteFile`), and readable by the owner only; the phone is handed
  the certificate, never a key.
- The leaf lasts 397 days and is issued again under the same authority, so
  the phone is not asked twice.
- Notices do not use Web Push: that sends every notice, encrypted, through
  Google's or Apple's service, and needs the computer to reach the
  internet. The page asks the computer every 30 seconds from a worker
  timer and shows a notice through its service worker. The price, said in
  the page and the guide: notices arrive while the phone keeps the app
  alive, which is minutes, not hours.
- A notice says that an answer is ready or what waits for a yes (the
  approval's own summary); it never carries an answer's text. The guide
  says that the summary can show on a lock screen.
- The phone's page does not show the authority's fingerprint: it came over
  a connection the phone does not trust yet. The person compares what the
  phone's own settings show for the installed certificate with what the
  computer's window shows.
- Speech: the phone records, the computer's recogniser writes it down
  (`POST /api/phone/heard`, one at a time, a minute at most and only in
  the form the page writes, 16 kHz, one channel, 16 bits), the text goes
  into the box and is not sent by itself. The recording is deleted.
- A photo or a document goes into `from-phone` in the brain
  (`POST /api/phone/file`, 25 MB a file and 2 GB in the folder, never over
  a file that is there). A picture must be the picture its name says; a
  document is taken by its extension and read later by the same readers
  as any document.
- Outside the home: the WireGuard tunnel that exists. It is free, it has
  no party in between, and the constraint above covers its addresses.

## What is not done, and why it is said

- **Not checked on a real phone.** The walk is Chrome with a phone's
  screen, its own certificate store and a stand-in microphone. Android's
  Chrome shares that engine; an iPhone does not, and its steps in the
  guide are Apple's documented ones.
- **Android shows "network may be monitored"** after a person installs any
  authority. It is true of authorities in general and cannot be removed;
  the guide says the certificate can vouch only for home addresses.
- **Web Push** stays possible later as a choice a person makes knowingly.
- **Approval from the lock screen** needs notices with actions that work
  while the app is not alive, so it waits for that choice.
