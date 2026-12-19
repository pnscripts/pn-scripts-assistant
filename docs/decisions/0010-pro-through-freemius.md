# ADR 0010: Pro through Freemius

**Status:** accepted · **Date:** 2026-12-13

## The request

The owner's decision of 06.12.2026: the core stays free and MIT; Pro for
individuals is sold through Freemius, which is the seller of record (it takes
the payment, the VAT and the refunds and buys the licence from us). The
store, the product and the plan exist: store 23893, product 48856 (an App),
plan „Pro“ 86291, pricing 135428. Pro is a subscription, by the month or by the year (owner,
13.12.2026); a licence without an end is not sold. Done means a buyer can pay
from inside the program and have Pro on their computer.

## What Freemius offers a program that is not a WordPress plugin

Read on 13.12.2026 in Freemius's own documentation
(`freemius.com/help/documentation/saas/integrating-license-key-activation`,
`.../saas/app-integration`, `.../checkout/integration/hosted-checkout`, and the
API reference for `licenses/activate`, `licenses/deactivate` and
`installs/{id}/license.json`):

- **Checkout**: a hosted page, `checkout.freemius.com/product/{product}/plan/{plan}/`,
  with `billing_cycle` and the other Buy Button options as query parameters.
  The buyer gets the licence key by mail, on the invoice and in the customer
  portal (`users.freemius.com`). Sandbox checkouts need a token made with the
  product's secret key, so they are made from the dashboard, never here.
- **Activate**: `POST /v1/products/{product}/licenses/activate.json` with
  `uid` (32 characters, made by the program and the same every time on one
  device), `license_key`, `title`, `version`. No Authorization header. The
  answer names the install, the plan and the pricing. Errors:
  `invalid_license_key`, `license_expired`, `license_utilized`,
  `license_activated`, `license_error`.
- **Check**: `GET /v1/products/{product}/installs/{install}/license.json?uid=&license_key=`,
  no Authorization header; the licence with `plan_id`, `expiration` (null for a
  licence without an end, which is not sold but honoured if one exists),
  `is_cancelled`, `secret_key`, `environment` (1 for sandbox).
- **Deactivate**: `POST /v1/products/{product}/licenses/deactivate.json` with
  `uid`, `install_id`, `license_key`; no Authorization header.
- Not documented: an offline grace, what a refund does to a licence (it is
  read here as cancelled or not found, and both end Pro), whether the hosted
  checkout takes a `language`.

## Options compared

| | A. The program asks Freemius itself (chosen) | B. A licence server of ours | C. Keys signed by us, sent by hand |
|---|---|---|---|
| How | the public licence API above, from the program | Freemius webhooks to pnscripts.com, which signs an offline licence (Ed25519) the program verifies | each sale, we sign a key and mail it |
| Secrets | none in the program; none on our side | the product secret key on our server (webhook signatures) | our signing key |
| Works offline | after a check, for a grace period | for as long as the signed licence says | always |
| Refunds and cancelling | seen at the next check | seen when the webhook arrives and the licence is not renewed | never seen |
| Work and running cost | this ADR; nothing to run | a webhook endpoint, a key store, a release train of the site; a server that must be up | a person per sale |
| Fits "local first" | the program talks to Freemius about one key, about once a day | the program talks to us instead | yes |

**A** is the one that lets a buyer pay today with nothing new to run and no
secret anywhere near the program. **B** stays open as a later step if
offline licences for months are asked for (the `pro` package hides the check
behind one function, so the program would change in one place). **C** does
not scale and never learns about a refund.

## Decision

1. **Package `pro`** (`clients/internal/brain/pro`) holds everything: the ids,
   the checkout links, the client of the three calls, and `Decide`, which says
   what a kept licence means at a given time. No secret key exists in the
   program; the ids are public (they are in every checkout link).
2. **Get Pro** opens `checkout.freemius.com/product/48856/plan/86291/` with
   `billing_cycle` (annual or monthly) and `pricing_id=135428` in the
   person's own browser: through the server in the window (it cannot follow a
   link itself), in the device's own browser elsewhere. Prices are not written
   in the program; the checkout shows them, with any VAT.
3. **The key** is typed in the window only (`/api/pro/` is in
   `fromTheWindowOnly` and `madeAtThisComputerOnly`). The id Freemius gets is a
   hash of the system's machine id with this program's name (Linux
   `/etc/machine-id`, Windows `MachineGuid`, macOS `IOPlatformUUID`; random and
   kept with the licence where there is none). The device title is "PN Scripts
   Assistant on Linux" (Windows, macOS): never the computer's own name, which
   is often its owner's.
4. **Kept** as `pro-licence.json` in the brain's folder, sealed with the
   brain's key like everything personal (ADR 0008), 0600. The key is added to
   the redaction list, so no log or record shows it; the page shows its last
   four characters.
5. **Checked** about once a day (`CheckEvery`), an hour after a check that
   did not get through (`RetryAfter`), and at once when the state needs it.
   Freemius saying no (cancelled, refunded, not on this computer, unknown key,
   an answer for another product, plan or key) ends Pro at once. A check that
   does not get through (no network, a timeout, 5xx, 429, an answer that is
   not a licence) leaves Pro working for **14 days** after the last good
   check (`GraceOffline`). A subscription past its end date keeps Pro for **3
   days** (`GraceExpired`) so a renewal can be learned by the next check.
6. **Not believed**, each ending in "needs a check" or "free", never in Pro:
   a state whose computer id is not this computer's (a brain folder copied or
   carried elsewhere: Pro is activated there on its own place); a plain file
   where the sealed brain writes a sealed one; a file that cannot be read; a
   file naming another product or plan; a last check or a time already seen
   that lies more than 2 hours ahead of the clock (a clock turned back). A
   good check records Freemius's own clock (its `Date` header), so a check
   from a turned-back clock does not make it good.
7. **What Pro unlocks** (`pro.Features`): today the five ready automatic tasks
   for a small business (`routines.ProTemplates`). The gate is in
   `brain.AddRoutine`, where every way of making a routine passes. Nothing
   that is free today is taken away. A routine made from a Pro template stays
   its person's when Pro ends: it is their routine, in their words. From
   1.7.0 also the workbook for the accountant (`pro.Accountant`, decided in
   `brain.PackForAccountant`) and notes written on a phone away from home
   (`pro.Phone`, decided in the server's `handlePhoneNotes`; refused notes go
   into the phone's message box, never lost). The phone app itself is free
   (ADR 0013).
8. **Privacy**: Freemius is asked only about a key its owner typed, in any
   privacy mode, as an update check is; `internal/outside` lists
   `api.freemius.com` with that condition, and the checkout and account pages
   as opened by the person only.

## What the gate is not

The core is MIT. Anybody may build it with the check taken out, and nothing
here pretends otherwise: the gate stops honest mistakes and easy shortcuts,
and Pro sells convenience, ready work and the development of the program.
Should Pro ever hold code that must not be free, it goes into a separate
closed module, as the owner's decision of 06.12.2026 allows.

## Steps outside the program (the Freemius dashboard, not done from here)

- Refund policy and its period; licence settings (activations per licence,
  keys shown to buyers, which is the default for an App); the customer
  portal's custom download link to the release page.
- A sandbox purchase from the dashboard to see activate, check and
  deactivate against the real API once, before the plan is made public.
- Webhooks and the secret key are not used by this decision; the secret key
  stays in the dashboard.
