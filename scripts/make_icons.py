#!/usr/bin/env python3
"""Rasterize the Playlet mark with GdkPixbuf and package a multi-size ICO."""
import struct
from importlib import import_module
from pathlib import Path

import gi

gi.require_version('GdkPixbuf', '2.0')
GdkPixbuf = import_module('gi.repository.GdkPixbuf')

APPS = Path(__file__).resolve().parents[1] / 'apps'
MARK = APPS / 'desktop/public/mark.svg'
ICONS = APPS / 'desktop/src-tauri/icons'
LAUNCHER = APPS / 'android/android/app/src/main/res'


def main():
    original = GdkPixbuf.Pixbuf.new_from_file_at_scale(str(MARK), 1024, 1024, True)

    def png(size):
        pixels = original.scale_simple(size, size, GdkPixbuf.InterpType.HYPER)
        ok, data = pixels.save_to_bufferv('png', [], [])
        if not ok:
            raise RuntimeError(f'Could not encode {size}px icon')
        return data

    for name, size in [('32x32', 32), ('128x128', 128), ('128x128@2x', 256), ('icon', 512)]:
        (ICONS / f'{name}.png').write_bytes(png(size))

    sizes = (16, 24, 32, 48, 64, 128, 256)
    index = bytearray(struct.pack('<HHH', 0, 1, len(sizes)))
    offset = len(index) + 16 * len(sizes)
    images = []
    for size in sizes:
        data = png(size)
        dimension = size % 256  # ICO uses 0 to represent 256 pixels.
        index.extend(struct.pack('<BBBBHHII', dimension, dimension, 0, 0, 1, 32, len(data), offset))
        images.append(data)
        offset += len(data)
    (ICONS / 'icon.ico').write_bytes(index + b''.join(images))

    (APPS / 'android/assets/mark.png').write_bytes(png(256))
    for density, size in [('mdpi', 48), ('hdpi', 72), ('xhdpi', 96), ('xxhdpi', 144), ('xxxhdpi', 192)]:
        (LAUNCHER / f'mipmap-{density}/ic_launcher.png').write_bytes(png(size))


if __name__ == '__main__':
    main()
