"""Optional release information sidecars from Apple Music catalog metadata."""

from pathlib import Path


def _duration(value):
    if not isinstance(value, int) or value < 0:
        return ''
    minutes, rem = divmod(value, 60000)
    seconds, ms = divmod(rem, 1000)
    return f'{minutes}:{seconds:02d}.{ms:03d}'


def render_release_info(collection):
    attrs = collection.catalog_attributes or {}
    label = 'Playlist' if getattr(collection, 'kind', '') == 'playlist' else 'Album'
    lines = [f'{label}: {collection.title}']
    for label, key in [('Artist', 'artistName'), ('Release date', 'releaseDate'), ('Copyright', 'copyright')]:
        if attrs.get(key):
            lines.append(f'{label}: {attrs[key]}')
    if attrs.get('genreNames'):
        lines.append('Genres: ' + ', '.join(attrs['genreNames']))
    durations = [t.duration_ms for t in collection.tracks]
    if durations and all(isinstance(v, int) for v in durations):
        lines.append('Album length: ' + _duration(sum(durations)))
    traits = attrs.get('audioTraits') or []
    audio = []
    if 'hi-res-lossless' in traits:
        audio.append('Hi-Res Lossless')
    elif 'lossless' in traits:
        audio.append('Lossless')
    if attrs.get('isAppleDigitalMaster') or attrs.get('isMasteredForItunes'):
        audio.append('Apple Digital Master')
    if 'atmos' in traits:
        audio.append('Dolby Atmos')
    if audio:
        lines.append('Audio: ' + ' · '.join(audio))
    notes = attrs.get('editorialNotes') or {}
    for key, label in [('short', 'Short description'), ('standard', 'Standard description')]:
        if notes.get(key):
            lines.extend(['', label + ':', notes[key]])
    lines.extend(['', 'Tracks:'])
    disc = None
    for position, track in enumerate(collection.tracks, 1):
        next_disc = track.disc_number or 1
        if next_disc != disc:
            disc = next_disc
            lines.extend(['', f'Disc {disc}'])
        number = track.track_number or position
        details = _duration(track.duration_ms)
        if track.release_date:
            details += ('; ' if details else '') + 'released ' + track.release_date
        lines.append(f'  {number} {track.title}' + (f' ({details})' if details else ''))
    return '\n'.join(lines) + '\n'


def write_release_info(directory, collection):
    path = Path(directory) / 'release-extra' / 'release-info.txt'
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(render_release_info(collection), encoding='utf-8')
    return path
