"""Rasterize the Playlet mark for both platforms using GdkPixbuf and Pillow."""
import gi
from pathlib import Path
from PIL import Image

gi.require_version('GdkPixbuf', '2.0')
from gi.repository import GdkPixbuf

root = Path(__file__).resolve().parents[1] / 'apps'
svg = root/'desktop/public/mark.svg'
buf = GdkPixbuf.Pixbuf.new_from_file_at_scale(str(svg), 1024, 1024, True)
mark = Image.frombytes('RGBA', (1024,1024), buf.get_pixels())
icon = root/'desktop/src-tauri/icons'

def save(file, size):
    mark.resize((size, size), Image.Resampling.LANCZOS).save(file)

for name, size in [('32x32',32), ('128x128',128), ('128x128@2x',256), ('icon',512)]:
    save(icon/(name+'.png'), size)
mark.save(icon/'icon.ico', sizes=[(s,s) for s in [16,24,32,48,64,128,256]])
save(root/'android/assets/mark.png', 256)
for name, size in [('mdpi',48),('hdpi',72),('xhdpi',96),('xxhdpi',144),('xxxhdpi',192)]:
    save(root/f'android/android/app/src/main/res/mipmap-{name}/ic_launcher.png', size)
