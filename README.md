# ClickGrab

Hold **Ctrl + Alt** and **right-click** a video in your browser. It downloads to your Downloads folder.

## Install (Windows 11; Chrome, Edge, Brave or another Chromium browser)

1. Run `ClickGrab.exe`. If Windows says "Windows protected your PC", that is because the app isn't
   code-signed: choose **More info > Run anyway**. It downloads yt-dlp, Deno and FFmpeg (about 275 MB).
2. Open `chrome://extensions` and turn on **Developer mode**.
3. Click **Load unpacked** and paste the folder path setup copied for you
   (`%LOCALAPPDATA%\ClickGrab\extension`).

To change the hotkey, click the ClickGrab icon in the browser toolbar.

## What it can't download

- Copy-protected (DRM) video: Netflix, Disney+, Prime Video, Spotify and similar.
- Live streams that are still running.
- Videos outside the browser, and on the browser's own pages.
- Firefox isn't supported.

Closing the browser stops downloads in progress. Only download what you have the right to.

## How it works

The extension finds the clicked video: the post's own link, the file, or the stream the page loaded.
It passes that to `ClickGrab.exe`, which runs yt-dlp. If a site refuses, it retries with your browser's
cookies for that site, kept in a temporary file that is deleted afterwards. Nothing is sent anywhere
except to the sites being downloaded from. yt-dlp updates itself at most once a day.

- Something failing? See `%LOCALAPPDATA%\ClickGrab\log.txt`.
- Uninstall: run `"%LOCALAPPDATA%\ClickGrab\ClickGrab.exe" uninstall`, then remove the extension and that folder.
- Build from source: install Go and run `build.sh`.

## License

[MIT](https://github.com/ferdidisanti/grabany/blob/main/LICENSE)
