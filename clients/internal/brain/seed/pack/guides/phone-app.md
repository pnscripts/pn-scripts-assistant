# The phone as an app

A phone connected to the assistant can keep it on the home screen like any
app, tell you when an answer is ready, take what you say with its own
microphone, and send a photo. Everything still runs on your computer: the
phone is a window to it, in your home network.

## First: connect the phone
At the computer open **Settings**, the card **Phone**, and connect the phone
with the picture or the short code. Then allow connected devices under
**Reached from**. The phone's microphone and camera work from this moment.

## Then: let the phone trust your computer
A phone installs an app, and shows its notices, only from an address it
trusts. Your computer has no name on the internet, so it vouches for itself:

1. At the computer, in **Settings**, **Phone**, press **Set up** next to
   **The phone as an app**. The computer makes a certificate that can vouch
   only for addresses of a home network, never for a site on the internet.
2. On the phone open the menu, **This phone**, **As an app**, and press
   **Download the certificate**.
3. In the phone's settings search for "certificate", choose to install a
   CA certificate and pick the downloaded file. The phone warns you, as it
   does for every such certificate. Then find it in the phone's settings
   among the trusted credentials (the user's own) and compare its SHA-256
   fingerprint with the long line of letters and digits in **Settings**,
   **Phone** on the computer. They must be the same; if they are not,
   remove the certificate from the phone.
4. Close the browser completely and open the assistant again.

It is done once per phone. Removing the certificate in the phone's settings
undoes it.

What this trust means: the phone will believe, without a warning, a device
at an address of a home network that holds your computer's key. The key
stays on your computer, sealed with the assistant's memory when the memory
is sealed. The limit to home networks is applied by the program that checks
the certificate: Chrome applies it. Other apps on an Android phone do not
trust certificates you install unless they choose to, and one that does
might not apply the limit.

If the computer can no longer read that key (the memory was restored
without it, or a file was damaged), Settings, Phone says so and offers
**Start over**. That makes a new certificate, and each phone installs it
again in the same three steps.

On an iPhone the same file is installed as a profile: after the download
open **Settings**, **Profile Downloaded**, install it, then turn it on under
**General**, **About**, **Certificate Trust Settings**. Installing an app and
its notices need iOS 16.4 or newer, and the app is added from Safari's share
menu, **Add to Home Screen**. The steps for both kinds of phone are the ones
Android and Apple document. We have walked the app itself in Chrome at a
phone's size on a computer, not yet on a real phone.

## Install and notices
When the phone trusts the computer, **As an app** shows **Install** (or tells
you to choose "Add to Home screen" in the browser's menu). **Turn on
notices** lets the phone tell you when an answer is ready or something waits
for your yes. A notice about an answer says only that it is ready. A
notice about something that waits names it, in the words of the question
(for example which mail is to be sent), and a phone may show that on its
lock screen; leave notices off if that is more than you want there.

Notices come while the app is open or was left a short while ago. A phone
stops an app it has not shown for some minutes, and then nothing can arrive
until you open it again: the assistant uses no notification service of
Google or Apple, because that would send word of your day through them.

## Speaking and photos
The microphone button next to the message box records up to a minute. What
you said is turned into text by the computer and put in the box for you to
read and send; the recording is not kept. The paperclip opens the phone's
camera and files: a photo or a document (up to 25 MB) is kept in the folder
**from-phone** inside the assistant's folder on the computer and attached
to your message. They are ordinary files there, yours to open, move or
delete, and are not sealed the way the memory itself is. The folder takes
up to 2 GB.

## Away from home
The phone reaches the computer in the home network. For reaching it from
outside, the computer has **From outside your house** on the screen
**Reaching it**: a private WireGuard tunnel between your phone and
your computer, free, with no service in between. Nothing here is opened to
the internet.

When the computer cannot be reached, the app says so and offers **Try
again**.

## With PN Scripts Assistant Pro
With Pro active on the computer, the page that says the computer cannot be
reached also has **A note for later**. What you write is kept on the phone
and goes to your list the next time the phone reaches the computer. Until
then it lies in the phone's browser as you typed it, not in the assistant's
protected memory, so keep passwords out of it. The phone keeps up to 50
notes.
