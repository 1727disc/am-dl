"""Download optional Apple Music artist information and motion artwork."""
from __future__ import annotations

import json
import os
import re
import subprocess
import tempfile
from pathlib import Path
from urllib.parse import urlencode, urljoin, urlsplit

ARTIST_VIDEOS = {
    'motionArtistSquare1x1': 'artist_square',
    'motionArtistWide16x9': 'artist_wide',
    'motionArtistFullscreen16x9': 'artist_fullscreen',
    'motionArtistSingular16x9': 'artist_singular',
}
RELEASE_VIDEOS = {'motionDetailSquare': 'square', 'motionDetailTall': 'tall'}
RELEASE_PREVIEWS = {
    'motionDetailSquare': 'square', 'motionDetailTall': 'tall',
    'motionSquareVideo1x1': 'square_video', 'motionTallVideo3x4': 'tall_video',
    'motionWideVideo21x9': 'wide',
}


def _url(url):
    if urlsplit(url).scheme not in ('http', 'https') or not urlsplit(url).netloc:
        raise ValueError('invalid artwork URL')
    return url


def _get(http, url, headers=None):
    response = http(_url(url), b'', headers or {}, 'GET')
    if response.status != 200:
        raise ValueError(f'Apple request returned HTTP {response.status}')
    return response.body


def catalog_item(http, storefront, kind, identifier, token, media_token=''):
    if kind not in ('artists', 'songs', 'albums', 'playlists') or not re.fullmatch(r'[a-zA-Z0-9.\-]+', identifier):
        raise ValueError('invalid catalog item')
    params = {'extend': 'artistBio,bornOrFormed,origin,isGroup,keyColor,editorialArtwork,editorialVideo',
              'include': 'artists,albums' if kind == 'songs' else 'artists', 'art[url]': 'c,f', 'platform': 'web'}
    url = f'https://amp-api.music.apple.com/v1/catalog/{storefront}/{kind}/{identifier}?' + urlencode(params)
    headers = {'Authorization': 'Bearer ' + token, 'Origin': 'https://beta.music.apple.com',
               'Referer': 'https://beta.music.apple.com/'}
    if media_token:
        headers['Media-User-Token'] = media_token
    doc = json.loads(_get(http, url, headers))
    data = doc.get('data') or []
    if not data:
        raise ValueError('Apple returned no catalog item')
    return data[0]


def _save_once(path, content):
    path.parent.mkdir(parents=True, exist_ok=True)
    try:
        with path.open('xb') as f:
            f.write(content)
    except FileExistsError:
        return False
    return True


def save_image(http, target, image):
    template = image.get('url', '') if isinstance(image, dict) else ''
    if not template or target.exists():
        return
    width, height = image.get('width') or 1200, image.get('height') or 1200
    url = template.replace('{w}', str(width)).replace('{h}', str(height)).replace('{c}', 'bb').replace('{f}', 'png')
    url = re.sub(r'\.(?:jpeg|jpg|webp)(?=\?|$)', '.png', url, flags=re.I)
    data = _get(http, url, {'Accept': 'image/png'})
    if not data.startswith(b'\x89PNG\r\n\x1a\n'):
        raise ValueError('artwork server did not return PNG')
    _save_once(target, data)


def _best_video(http, url):
    url = _url(url)
    content = _get(http, url).decode('utf-8-sig')
    lines = [line.strip() for line in content.splitlines()]
    options = []
    for i, line in enumerate(lines):
        if line.startswith('#EXT-X-STREAM-INF:') and i + 1 < len(lines):
            resolution = re.search(r'RESOLUTION=(\d+)x(\d+)', line)
            bandwidth = re.search(r'(?:^|,)BANDWIDTH=(\d+)', line)
            if resolution and lines[i + 1] and not lines[i + 1].startswith('#'):
                options.append((int(resolution[1]) * int(resolution[2]), int(bandwidth[1]) if bandwidth else 0, urljoin(url, lines[i + 1])))
    return _url(max(options)[2]) if options else url


def save_motion(http, target, video, *, runner=subprocess.run):
    if not video or target.exists():
        return
    selected = _best_video(http, video)
    target.parent.mkdir(parents=True, exist_ok=True)
    fd, temp = tempfile.mkstemp(prefix='.motion-', suffix='.mp4', dir=target.parent)
    os.close(fd)
    try:
        result = runner(['ffmpeg', '-nostdin', '-loglevel', 'error', '-y', '-i', selected,
                         '-map', '0:v:0', '-c', 'copy', temp], stdout=subprocess.DEVNULL,
                        stderr=subprocess.PIPE, check=False)
        if result.returncode or not os.path.getsize(temp):
            raise RuntimeError('ffmpeg could not download motion artwork')
        if not target.exists():
            os.replace(temp, target)
    finally:
        if os.path.exists(temp):
            os.unlink(temp)


def save_artist(http, directory, attrs, *, extras, motion, report):
    directory = Path(directory) / 'artist-extra'
    def attempt(label, fn):
        try:
            fn()
        except Exception as exc:
            report(f'{label}: {exc}')
    if extras:
        logo = (attrs.get('editorialArtwork') or {}).get('musicContentColorLogoTrimmed') or {}
        attempt('artist logo', lambda: save_image(http, directory / 'logo.png', logo))
        if attrs.get('keyColor'):
            _save_once(directory / 'colors.json', (json.dumps({'keyColor': attrs['keyColor']}, indent=2) + '\n').encode())
        lines = [attrs.get('name') or '']
        if attrs.get('bornOrFormed'):
            label = 'Formed' if attrs.get('isGroup') is True else 'Born' if attrs.get('isGroup') is False else 'Born or formed'
            lines.append(f"{label}: {attrs['bornOrFormed']}")
        if attrs.get('origin'):
            lines.append(f"Origin: {attrs['origin']}")
        if attrs.get('genreNames'):
            lines.append('Genres: ' + ', '.join(attrs['genreNames']))
        if attrs.get('artistBio'):
            lines.extend(['', attrs['artistBio']])
        if len(lines) > 1:
            _save_once(directory / 'biography.txt', ('\n'.join(lines) + '\n').encode())
    if motion:
        for key, name in ARTIST_VIDEOS.items():
            item = (attrs.get('editorialVideo') or {}).get(key) or {}
            if extras:
                attempt(name + ' preview', lambda: save_image(http, directory / (name + '_preview_frame.png'), item.get('previewFrame') or {}))
            attempt(name + ' motion', lambda: save_motion(http, directory / (name + '_animated_artwork.mp4'), item.get('video', '')))


def save_release_motion(http, directory, attrs, *, previews, report):
    directory = Path(directory)
    videos = attrs.get('editorialVideo') or {}
    for key, name in RELEASE_VIDEOS.items():
        try:
            save_motion(http, directory / (name + '_animated_artwork.mp4'), (videos.get(key) or {}).get('video', ''))
        except Exception as exc:
            report(f'{name} release motion: {exc}')
    if previews:
        for key, name in RELEASE_PREVIEWS.items():
            try:
                save_image(http, directory / 'release-extra' / (name + '_preview_frame.png'), (videos.get(key) or {}).get('previewFrame') or {})
            except Exception as exc:
                report(f'{name} release preview: {exc}')
