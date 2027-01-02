# GrabAny

Hold **Ctrl + Alt** and **right-click** a video, image or GIF in your browser. It downloads to your Downloads folder.

## Install (Windows 11; Chrome, Edge, Brave or another Chromium browser)

1. Download the zip from [Releases](https://github.com/ferdidisanti/grabany/releases), unzip it and run
   `GrabAny.exe`. If Windows says "Windows protected your PC", that is because the app isn't
   code-signed: choose **More info > Run anyway**. It downloads yt-dlp, gallery-dl, Deno and FFmpeg (about 300 MB).
2. Open `chrome://extensions` and turn on **Developer mode**.
3. Click **Load unpacked** and paste the folder path setup copied for you
   (`%LOCALAPPDATA%\GrabAny\extension`).

To change the hotkey, click the GrabAny icon in the browser toolbar.

## Uninstall

Run `Uninstall GrabAny.exe` from the zip, or use Windows **Settings > Apps > Installed apps**. It removes the
app, everything it downloaded to work (yt-dlp, gallery-dl, Deno, FFmpeg, caches) and the whole `%LOCALAPPDATA%\GrabAny`
folder. The videos and images you saved are kept.

Browsers don't let programs remove extensions, so take GrabAny off `chrome://extensions` yourself.

## What you get

- **Videos:** the best quality available, usually MP4.
- **Images:** the original file, in full size where the site offers it. On hundreds of image sites,
  gallery-dl finds the original.
- **Albums:** add **Shift** to the hotkey to save every picture in a post into its own folder in Downloads
  (up to 200). This works on the sites gallery-dl supports; some need you to be logged in.
- **GIFs:** a real GIF is saved as `.gif`. Many sites (X, Reddit) show "GIFs" that are really short videos;
  those are saved as MP4.
- **Video thumbnails:** the video, not the thumbnail picture.

## What it can't download

- Copy-protected (DRM) video: Netflix, Disney+, Prime Video, Spotify and similar.
- Live streams that are still running.
- Videos outside the browser, and on the browser's own pages.
- Firefox isn't supported.

Closing the browser stops downloads in progress. Only download what you have the right to.

## How it works

The app downloads images itself. For videos, the extension finds the clicked one: the post's own link, the file, or the stream the page loaded.
It passes that to `GrabAny.exe`, which runs yt-dlp or, for
picture sites, gallery-dl. If a site refuses, it retries with your browser's
cookies for that site, kept in a temporary file that is deleted afterwards. Nothing is sent anywhere
except to the sites being downloaded from. Both update themselves at most once a day.

- Something failing? See `%LOCALAPPDATA%\GrabAny\log.txt`.
- Build from source: install Go and run `build.sh`. It also makes the release zip if `zip` is installed.

## License

[MIT](https://github.com/ferdidisanti/grabany/blob/main/LICENSE)
