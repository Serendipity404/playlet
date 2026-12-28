"""Recreate the two original, silent Playlet shorts. Requires Pillow and ffmpeg."""
from PIL import Image, ImageDraw, ImageFilter
import math, random, subprocess
from pathlib import Path

folder = Path(__file__).resolve().parents[1]/'native/sources/media'
folder.mkdir(exist_ok=True,parents=True)
width, height = 960, 540

def blend(a,b,t):
    return tuple(round(x*(1-t)+y*t) for x,y in zip(a,b))

def scene(t, night):
    sky = Image.new('RGB',(width,height))
    d = ImageDraw.Draw(sky)
    top,mid,bottom = ((5,15,52),(57,115,150),(240,178,143)) if night else ((48,67,135),(210,120,137),(255,209,139))
    for y in range(height):
        c=blend(top,mid,y/200) if y<200 else blend(mid,bottom,min(1,(y-200)/155))
        d.line((0,y,width,y),fill=c)
    rng=random.Random(2048)
    for i in range(160):
        x,y=rng.randrange(width),rng.randrange(215)
        lum=0.34+0.28*math.sin(2*math.pi*t+i)
        d.point((x,y),blend(sky.getpixel((x,y)),(255,244,217),lum))
    x,y=623,245-83*t
    sun=(255,243,211) if night else (255,231,151)
    halo=Image.new('L',sky.size)
    ImageDraw.Draw(halo).ellipse((x-100,y-100,x+100,y+100),175)
    sky.paste(sun, (0,0,width,height), halo.filter(ImageFilter.GaussianBlur(60)))
    d.ellipse((x-56,y-56,x+56,y+56),sun)
    for j in range(5):
        color=blend(mid,(8,20,47),0.25+j*.17)
        line=[]
        for u in range(-6,width+10,5):
            v=u+20*t*(j+1)
            lev = math.sin(.009*v+j*2.7)*54 + math.sin(v*.023+j*3.1)*15 + 3*math.sin(v*.183+j*2)
            line.append((u,296+22*j+lev-(48 if not night else 0)*math.cos(.005*v)))
        d.polygon(line+[(width,height),(0,height)],color)
    if night:
        for v in range(355,height):
            d.line((0,v,width,v),blend((62,112,149),(7,17,46),(v-355)/185))
        for i in range(700):
            v=rng.randint(355,539); u=rng.randint(-20,960)+12*math.sin(t*7+i)
            a=abs(u-x)/(40+.45*(v-355)); c=(255,226,191) if a<rng.random() else (84,154,179)
            d.line((u,v,u+2+(v-345)/12,v),blend((35,70,107),c,.28+.25*math.sin(t*9+i)))
    for i in range(6):
        u=92+t*410+i*29; v=200-80*t+18*math.sin(i*2.3+t*3)
        d.line((u-7,v-math.sin(31*t+i)*4,u,v+1,u+7,v-math.sin(31*t+i)*4),(19,25,61),2)
    return sky

for name,night in [('cloud',False),('sea',True)]:
    jobs=[]
    for res in (360,540):
        out=folder/f'{name}-{res}'
        cmd=['ffmpeg','-v','error','-y','-f','rawvideo','-pix_fmt','rgb24','-s','960x540','-r','20','-i','-','-an','-vf',f'scale=-2:{res},format=yuv420p','-c:v','libx264','-threads','2','-g','40','-sc_threshold','0','-crf','23','-preset','fast']
        cmd+=['-f','hls','-hls_time','2','-hls_list_size','0','-hls_playlist_type','vod',str(out)+'.m3u8'] if night else ['-movflags','+faststart',str(out)+'.mp4']
        jobs.append(subprocess.Popen(cmd,stdin=subprocess.PIPE))
    for i in range(240):
        img=scene(i/239,night)
        if i==90: img.save(folder/f'{name}.jpg',quality=94)
        for job in jobs: job.stdin.write(img.tobytes())
    for job in jobs:
        job.stdin.close()
        if job.wait(): raise SystemExit('ffmpeg failed')
