# GrabAny

Hold **Ctrl + Alt** and **right-click** a video, image or GIF in your browser. It downloads to your Downloads folder.
Or **drag** it: a panel opens where you can drop it on the folder you want.
Or press **Alt + Shift + S** and click several, to save them together.

![A picture is saved with the hotkey, another by dragging it to a folder, and then three at once](docs/demo.gif)

**Your privacy, in short**

- No account, no tracking, no GrabAny server. Downloads go straight from the site to your PC.
- It tries without your logins. It only borrows one if a download fails without it, and you can switch that off.
- It is free, and all the code is here. [The details](#your-logins-and-cookies)

## Install (Windows 11; Chrome, Edge, Brave or another Chromium browser)

1. Download the zip from [Releases](https://github.com/ferdidisanti/grabany/releases). Right-click it, choose **Extract All**,
   and put the `GrabAny` folder somewhere it can stay, such as Documents. GrabAny runs from that folder.
2. In the folder, run `GrabAny.exe`. If Windows says "Windows protected your PC", that is because the app isn't
   code-signed: choose **More info > Run anyway**. It downloads yt-dlp, gallery-dl, Deno and FFmpeg (about 300 MB).
3. Open `chrome://extensions` and turn on **Developer mode**.
4. Click **Load unpacked** and choose the `extension` folder inside your `GrabAny` folder.
5. Refresh the pages you have open. To keep the GrabAny icon in sight, click the puzzle piece in the toolbar and then the pin.

![Developer mode is at the top right, Load unpacked at the top left](docs/install.png)

"Developer mode" only lets the browser use extensions that don't come from its store. Nothing else changes.

Everything is in that one folder:

| | |
|---|---|
| `GrabAny.exe` | the app; run it again to repair or update |
| `Uninstall GrabAny.exe` | removes everything |
| `extension` | the browser extension |
| `tools` | yt-dlp, gallery-dl, Deno and FFmpeg |
| `cache`, `partial` | what the tools remember, and downloads in progress |
| `history.jsonl` | the list of what you saved |
| `log.txt` | downloads that failed |

**Updating:** the GrabAny icon says "new" when there is a new version. Get it from the toolbar popup, unzip the new version anywhere and run its `GrabAny.exe`. It offers to update the folder you already have. Then click the
reload arrow on GrabAny in `chrome://extensions`. Versions before 0.7.0 were in `%LOCALAPPDATA%\GrabAny`; they are moved to
the new folder, so repeat step 4 once.

**Moving the folder:** run `GrabAny.exe` in the new place and repeat step 4.

To change the hotkey, the folders, the drag panel or the colors, click the GrabAny icon in the browser toolbar.

## Uninstall

Run `Uninstall GrabAny.exe` in the `GrabAny` folder, or use Windows **Settings > Apps > Installed apps**. It removes the
app and everything it downloaded to work (yt-dlp, gallery-dl, Deno, FFmpeg, caches). The videos and images you saved are
kept, and so is anything else you put in that folder.

Browsers don't let programs remove extensions, so take GrabAny off `chrome://extensions` yourself.

## What you get

- **Videos:** the best quality available, usually MP4. In the toolbar popup you can set a maximum, such as 1080p, to keep
  files small, add subtitles, or save only the sound as MP3.
- **Images:** the original file, in full size where the site offers it. On hundreds of image sites,
  gallery-dl finds the original. The picture you see is saved right away, then replaced if a better one turns up.
  To keep just the one you see, turn off **Look for the original** in the toolbar popup.
- **Albums:** add **Shift** to the hotkey to save every picture in a post into its own folder inside your default folder
  (up to 200). This works on the sites gallery-dl supports; some need you to be logged in.
- **Animations on Pixiv** are saved as MP4.
- **GIFs:** a real GIF is saved as `.gif`. Many sites (X, Reddit) show "GIFs" that are really short videos;
  those are saved as MP4.
- **Video thumbnails:** the video, not the thumbnail picture.
- **Right after saving:** buttons to open the file, show it in its folder, move it to another folder, or undo (it goes to the Recycle Bin).

## Does it work on…?

GrabAny uses yt-dlp and gallery-dl, which together support well over a thousand sites, and it can save most plain videos
and pictures on any other page. Sites change all the time, so nothing is guaranteed.

These were tried for real in January 2027, with one public video each and without logging in:

| | |
|---|---|
| **Worked** | YouTube, TikTok, Instagram, Facebook, X, Bluesky, Pinterest, Twitch clips, Dailymotion, Streamable, Imgur, 9GAG, TED, BBC, Internet Archive |
| **Asked for a login** | Reddit, Vimeo (log in to them in your browser first) |
| **Refused** | Tumblr |

The test ran on a server, which sites trust less than a home connection, so you may have more luck than it did. YouTube, for
example, refused that server some of the time.

## Several at once

Press **Alt + Shift + S**, or click the GrabAny icon and then **Select several**. Click the pictures and videos you want, or **Select all
on screen**, scroll on for more, choose the folder, and save them together. Press Esc to stop.
You can change the shortcut at `chrome://extensions/shortcuts`.

## Folders

Click the GrabAny icon in the toolbar to add folders, for example one for each project.

- The one marked **Default** is used by the hotkey and for albums, and is the big area when you drag.
- Working on something else? Click another folder to make that the default.
- **Ask where to save each time** shows your folders after the hotkey, so you can click the one you want.
- Saved to the wrong one? Click **Move** on the message.

## Where did I get this?

**Downloads** in the toolbar popup lists everything you saved, with the page it came from, its title and author. Search by any of
these, open the file, or go back to the page. The list stays on your PC; you can clear it or switch it off at the bottom of that page.

If you save something you already have, GrabAny says so and asks whether you want it again. It recognises pictures by their content too,
so it also notices one you saved from another site. This uses the list, so it stops working if you switch that off.

## Long downloads

You can close the browser: GrabAny finishes the download on its own. If the PC is switched off, it goes on the next time you open
the browser, with the part it already has if the site allows that. Downloads that need your login wait for the browser too.

**Downloads** in the popup shows what is still going on, where you can pause, resume, try again or cancel.
Downloads from private windows are not written down anywhere, so those do stop when you close the browser.

## What it can't download

- Copy-protected (DRM) video: Netflix, Disney+, Prime Video, Spotify and similar.
- Live streams that are still running.
- Videos outside the browser, and on the browser's own pages.
- Firefox isn't supported.

Only download what you have the right to.

## Dragging

Start dragging a picture or video and a panel opens beside the mouse. The big area is your default folder and
your other folders are next to it. Drop on **Create or select folder** to pick a new one, which is then
remembered. Dropping anywhere else saves nothing.

- To drag a video, start on the picture, not on the player's buttons or time bar.
- Some sites use dragging for something else, or block it. Use the hotkey there.

## Your logins and cookies

Some posts can only be seen when you're logged in. GrabAny can download those by borrowing the login your browser
already has. This is exactly what happens.

**What is read**

- Nothing, for most downloads. Each one is first tried **without** your login.
- Only if that fails does the extension read your browser's cookies, for the addresses involved: the page, the link you
  clicked, and the video or image files. It hands them to `GrabAny.exe` on your PC, which tries again.
- Login cookies are included. Whoever holds these can act as you on that site, so they are as sensitive as a password.
- To rule this out completely, turn off **Use my logins when needed** in the toolbar popup.
- GrabAny doesn't read or ask for your passwords.

**What they are used for**

- They are used by GrabAny, yt-dlp or gallery-dl, and sent to the site they belong to. That site sees the download
  as coming from your account. Saving a lot in a short time could get an account limited.
- They are not sent to the makers of GrabAny. There is no GrabAny server, no tracking and no statistics.

**Where they are kept**

- In a temporary file in the `partial` folder, not encrypted, deleted when the download ends, is paused, or the browser is closed. If the PC crashes or
  loses power in the middle, the file is deleted the next time GrabAny starts. You can also delete the folder yourself.

**Pixiv**

gallery-dl can't use the browser's login for Pixiv. To save originals and albums there, click the GrabAny
icon in the toolbar and choose **Connect Pixiv**.

- You log in on Pixiv's own page. Pixiv returns a one-time code, which GrabAny passes to gallery-dl to get an access token.
- gallery-dl does this the way Pixiv's Android app does. It isn't an official Pixiv feature, so Pixiv
  could block it or object to it.
- The token gives access to your Pixiv account. It is stored on your PC, not encrypted, in
  `cache\gallery-dl.sqlite3` in the `GrabAny` folder, and stays there until you remove it. It is only sent to Pixiv.
- **Disconnect Pixiv** in the same place, or uninstalling GrabAny, deletes that file from your PC. It doesn't log you out on Pixiv's side.

**What else is stored or sent**

- `log.txt` lists the addresses of downloads that failed, including from incognito windows if you
  allowed GrabAny there. It holds no cookies or tokens. Look through it before sharing it.
- `history.jsonl` in the `GrabAny` folder lists what you saved and from which page, unless you switch that off. Downloads from
  private windows are never in it.
- Unfinished downloads are kept in `partial` in the `GrabAny` folder, with the addresses they need but never your logins. Failed
  ones are deleted after a week.
- The browser stores the folders you chose, and your settings, which it may sync to your browser account. Folders are not synced.
- The extension remembers the addresses of videos each tab loads, until the tab or the browser is closed.
- gallery-dl may keep temporary access tokens for some other sites in the same file as Pixiv's.
- Setup downloads the tools from GitHub, and yt-dlp and gallery-dl check GitHub for updates at most once a day.
- The extension asks GitHub at most once a day whether there is a new version of GrabAny. It sends nothing about you or your downloads.

**Why the extension asks for so much:** it has to work on every site, so it needs access to all sites, their cookies and
their network addresses. All the code is in this repository if you want to check.

## How it works

The extension finds what you clicked: the picture, the post's own link, the file, or the stream the page loaded.
It passes that to `GrabAny.exe`, which downloads pictures, plain video files and ordinary streams itself. For everything
else it runs yt-dlp or, for picture sites, gallery-dl. If that fails, it retries with your browser's
cookies, unless you turned that off (see [Your logins and cookies](#your-logins-and-cookies)).

What makes it fast:

- Files are fetched over up to 16 connections at once, and streams up to 24 pieces at a time. This helps most on sites that limit
  the speed of each connection. It can't go faster than your internet connection.
- On X and Reddit, it uses the stream the page is already playing, so nothing has to be looked up.
- Holding the hotkey's keys, or starting to drag, already starts `GrabAny.exe` and yt-dlp. They stay ready in the background for
  10 minutes after the last use, and stop when you close the browser, unless a download is going on. Your cookies are only read if a
  download fails without them.

- Something failing? The message says what to do. The technical details are in `log.txt` in the `GrabAny` folder.
- Build from source: install Go and run `build.sh`. It also makes the release zip if `zip` is installed.

## License

[MIT](https://github.com/ferdidisanti/grabany/blob/main/LICENSE)
