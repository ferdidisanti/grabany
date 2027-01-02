# Changelog

## 0.8.0

Save several things at once, and never lose a long download.

- **Several at once:** press Alt + Shift + S, click the pictures and videos you want, and save them together.
- **Long downloads:** they go on after you close the browser, and after a crash. The Downloads page has pause, resume, try again and cancel.
- **Videos:** choose a maximum quality, add subtitles, or save only the sound as MP3.
- **Downloads page:** a list of what you saved, with the page it came from. You can search, clear or switch it off. It stays on your PC.
- **Already saved:** GrabAny tells you if you have a file already, also if it came from another site.
- **After saving:** buttons to open the file, show it in its folder, move it or undo.
- **Ask where to save:** a switch shows your folders after the hotkey.
- **Failed downloads:** the message says what went wrong and what to do next.
- **Logins:** they are read only if a download fails without one, and you can switch that off.
- **Updates:** the icon tells you when there is a new version. It asks GitHub at most once a day.
- Fixed: most video files from https sites were downloaded the slow way.

**Updating from 0.7.0:** unzip, run `GrabAny.exe`, then click the reload arrow on GrabAny in `chrome://extensions`.

## 0.7.0

Everything is now in one folder, and downloads are much faster.

**One folder**
- GrabAny installs in the folder you unzip, so the app, the extension and the tools are all in one place.
- An older installation is moved there, with your settings and Pixiv login.
- Uninstalling only removes GrabAny's own files.

**Speed**
- Video files and ordinary streams are fetched over many connections at once.
- On X and Reddit, it uses the stream the page is already playing.
- The picture you see is saved right away, then replaced if a better original turns up.
- GrabAny gets ready as soon as you hold the hotkey's keys or start dragging.
- Follows the proxy set in Windows.

**Updating from an older version:** unzip, run `GrabAny.exe`, then in `chrome://extensions` click **Load unpacked** and choose the `extension` folder inside the new `GrabAny` folder.

## 0.6.0

Downloads are much faster.

- **Videos:** files and ordinary streams are fetched over many connections at once.
- **X and Reddit:** uses the stream the page is already playing, so nothing has to be looked up.
- **Pictures:** the one you see is saved right away, then replaced if a better original turns up.
- **Less waiting:** GrabAny gets ready as soon as you hold the hotkey's keys or start dragging.
- Follows the proxy set in Windows, and can be updated while it is running.

**Updating from an older version:** unzip, run `GrabAny.exe`, then click the reload arrow on GrabAny in `chrome://extensions`.

## 0.5.0

**New**
- Drag to save: drag a picture or video and drop it on your default folder, another folder or a new one.
- Choose where downloads go. The hotkey uses your default folder too.
- A redesigned toolbar popup, with light and dark themes.
- "Look for the original" can be turned off to save pictures as you see them, right away.

**Updating:** unzip, run `GrabAny.exe`, then press the reload button on GrabAny in your browser's extensions page.

## 0.4.0

**New**
- Albums: add Shift to the hotkey (Ctrl+Alt+Shift+right-click) to save every picture in a post, up to 200, into its own folder in Downloads.
- Original-size pictures on many more image sites, using gallery-dl.
- Pixiv: click the GrabAny icon and choose Connect Pixiv.
- Faster streams: eight parts are downloaded at the same time.
- An uninstaller that removes GrabAny and everything it downloaded to work.
- The README explains exactly how logins and cookies are used.

**Updating:** unzip, run `GrabAny.exe`, then press the reload button on GrabAny in your browser's extensions page.

## 0.3.0

GrabAny now comes with an uninstaller.

### New
- **`Uninstall GrabAny.exe`** removes the app, everything it downloaded to work (yt-dlp, Deno, FFmpeg) and the whole GrabAny folder. The videos, images and GIFs you saved are kept.
- GrabAny is also listed in Windows **Settings > Apps > Installed apps**.
- Temporary files and caches now stay inside GrabAny's folder, so cancelled downloads leave nothing behind.

### Update from an older version
1. Close your browser, unzip `GrabAny-v0.3.0.zip` and run `GrabAny.exe`.
2. Open `chrome://extensions` and click the reload arrow on GrabAny.

New here? Follow the install steps in the [README](https://github.com/ferdidisanti/grabany#readme).

### Good to know
- After uninstalling, remove the extension yourself on `chrome://extensions`; browsers don't let programs do that.
- Copy-protected (DRM) video, running live streams and Firefox aren't supported.
- Tested in Chromium on test pages and under Wine, not on the live sites.


## 0.2.0

GrabAny now downloads images and GIFs as well as videos. Hold **Ctrl + Alt** and **right-click** what you want.

### New
- **Images** are saved in the largest size the site offers.
- **GIFs:** a real GIF is saved as `.gif`. "GIFs" that are really short videos are saved as MP4.
- Clicking a video's thumbnail downloads the video.

### Update from v0.1.0
1. Close your browser, unzip `GrabAny-v0.2.0.zip` and run `GrabAny.exe`.
2. Open `chrome://extensions` and click the reload arrow on GrabAny.

New here? Follow the install steps in the [README](https://github.com/ferdidisanti/grabany#readme).

### Good to know
- Copy-protected (DRM) video, running live streams and Firefox aren't supported.
- Tested in Chromium on test pages and under Wine, not on the live sites.

## 0.1.0

First release. Hold **Ctrl + Alt** and **right-click** a video in Chrome, Edge, Brave or another Chromium browser, and it is saved to your Downloads folder.

### Install
1. Download `GrabAny-v0.1.0.zip` below, unzip it and run `GrabAny.exe`. The app isn't code-signed, so Windows may warn you: choose **More info > Run anyway**.
2. Open `chrome://extensions` and turn on **Developer mode**.
3. Click **Load unpacked** and paste the folder path that setup copied for you.

### Good to know
- Videos only for now; images and GIFs aren't supported yet.
- Copy-protected (DRM) video, running live streams and Firefox aren't supported.
- Tested with Chromium on test pages and under Wine, but not yet on a real Windows 11 PC or on the live video sites.
