#!/usr/bin/env python3
"""Four Ym_Bridge logo options (1024px PNG) + apply option 1 as the
temporary unified icon (server/icon.png, icon.ico, Android launcher).
Identity: a bridge carrying data between a phone and a laptop."""
import io, math, os, struct
from PIL import Image, ImageDraw, ImageFilter

S = 1024
ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
OUT = os.path.expanduser("~/workspace/your_files")
os.makedirs(OUT, exist_ok=True)
os.makedirs(os.path.join(ROOT, "assets"), exist_ok=True)

def canvas(top, bot, radius=220):
    img = Image.new("RGBA", (S, S), (0, 0, 0, 0))
    grad = Image.new("RGBA", (1, S))
    for y in range(S):
        t = y / S
        grad.putpixel((0, y), tuple(int(top[i] + (bot[i]-top[i])*t) for i in range(3)) + (255,))
    mask = Image.new("L", (S, S), 0)
    ImageDraw.Draw(mask).rounded_rectangle([8, 8, S-8, S-8], radius=radius, fill=255)
    img.paste(grad.resize((S, S)), (0, 0), mask)
    return img

W = (255, 255, 255, 255)

def phone(d, cx, cy, w=150, h=270, fill=W, screen=(13, 27, 42, 255)):
    d.rounded_rectangle([cx-w//2, cy-h//2, cx+w//2, cy+h//2], radius=34, fill=fill)
    d.rounded_rectangle([cx-w//2+16, cy-h//2+34, cx+w//2-16, cy+h//2-34], radius=18, fill=screen)
    d.ellipse([cx-11, cy+h//2-26, cx+11, cy+h//2-4], fill=screen)

def laptop(d, cx, cy, w=300, h=200, fill=W, screen=(13, 27, 42, 255)):
    d.rounded_rectangle([cx-w//2, cy-h//2, cx+w//2, cy+h//2-18], radius=26, fill=fill)
    d.rounded_rectangle([cx-w//2+18, cy-h//2+18, cx+w//2-18, cy+h//2-36], radius=14, fill=screen)
    d.rounded_rectangle([cx-w//2-34, cy+h//2-18, cx+w//2+34, cy+h//2+16], radius=16, fill=fill)

def arc(d, box, width, fill, start=180, end=360):
    d.arc(box, start=start, end=end, fill=fill, width=width)

# ---- Option 1: suspension bridge deck between phone (left) and laptop (right)
def logo1():
    img = canvas((0, 168, 150), (0, 82, 110))
    d = ImageDraw.Draw(img)
    C = (178, 235, 242, 255)
    # cables
    pts = [(170 + i*11.4, 470 - 300*math.sin(math.pi*i/60)) for i in range(61)]
    d.line(pts, fill=C, width=30, joint="curve")
    for x in range(300, 760, 92):
        t = (x-170)/684; y = 470 - 300*math.sin(math.pi*t)
        d.line([(x, y), (x, 560)], fill=C, width=18)
    # towers
    for tx in (330, 694):
        d.rounded_rectangle([tx-34, 250, tx+34, 640], radius=30, fill=W)
        d.rounded_rectangle([tx-15, 400, tx+15, 520], radius=14, fill=(0, 110, 115, 255))
    # deck with data dots travelling on it
    d.rounded_rectangle([120, 532, 904, 596], radius=32, fill=W)
    for i, x in enumerate(range(250, 800, 110)):
        d.ellipse([x-20, 544, x+20, 584], fill=(255, 176, 32, 255) if i % 2 else (0, 150, 136, 255))
    phone(d, 205, 790, 140, 250)
    laptop(d, 800, 790, 290, 195)
    # waves
    for wy, ph in ((700, 0),):
        pts = [(x, wy + 18*math.sin((x+ph)/80)) for x in range(360, 680, 10)]
        d.line(pts, fill=C, width=22, joint="curve")
    return img

# ---- Option 2: letter Y whose arms are a bridge, dot = data packet
def logo2():
    img = canvas((38, 64, 180), (10, 16, 48))
    d = ImageDraw.Draw(img)
    A = (94, 234, 212, 255); B = (96, 165, 250, 255)
    # Y arms as two arcs meeting in the middle
    d.line([(240, 220), (512, 520)], fill=A, width=96)
    d.line([(784, 220), (512, 520)], fill=B, width=96)
    d.line([(512, 520), (512, 800)], fill=W, width=96)
    for cx, cy, col in ((240, 220, A), (784, 220, B)):
        d.ellipse([cx-72, cy-72, cx+72, cy+72], fill=col)
        d.ellipse([cx-30, cy-30, cx+30, cy+30], fill=(10, 16, 48, 255))
    # bridge deck through the junction
    d.rounded_rectangle([150, 492, 874, 548], radius=28, fill=(255, 176, 32, 255))
    d.ellipse([462, 470, 562, 570], fill=W)
    d.ellipse([488, 496, 536, 544], fill=(255, 140, 0, 255))
    phone(d, 240, 800, 120, 215)
    laptop(d, 784, 800, 250, 170)
    return img

# ---- Option 3: phone + laptop linked by a double-headed bridge arrow
def logo3():
    img = canvas((124, 58, 237), (30, 10, 70))
    d = ImageDraw.Draw(img)
    phone(d, 255, 512, 230, 420)
    laptop(d, 745, 512, 380, 260)
    # bridge arc over the top with packets
    arc(d, [255, 150, 745, 560], 44, (196, 181, 253, 255))
    for t in (0.22, 0.5, 0.78):
        x = 500 + 245*math.cos(math.pi*(1-t)); y = 355 - 205*math.sin(math.pi*t)
        d.ellipse([x-34, y-34, x+34, y+34], fill=(255, 176, 32, 255))
        d.ellipse([x-15, y-15, x+15, y+15], fill=W)
    # two-way arrows in the middle
    d.rounded_rectangle([415, 470, 610, 522], radius=26, fill=W)
    d.polygon([(610, 440), (610, 552), (690, 496)], fill=W)
    d.rounded_rectangle([415, 560, 610, 612], radius=26, fill=(196, 181, 253, 255))
    d.polygon([(415, 530), (415, 642), (335, 586)], fill=(196, 181, 253, 255))
    return img

# ---- Option 4: minimal arch bridge, nodes = devices, dark premium
def logo4():
    img = canvas((24, 28, 38), (8, 10, 16), radius=240)
    d = ImageDraw.Draw(img)
    G = (52, 211, 153, 255); T = (45, 212, 191, 255)
    # big arch
    arc(d, [170, 240, 854, 800], 58, G)
    arc(d, [250, 320, 774, 800], 26, T)
    # deck
    d.rounded_rectangle([130, 600, 894, 664], radius=32, fill=W)
    # hangers
    for x in range(300, 760, 92):
        t = (x-170)/684
        y = 520 - 280*math.sin(math.pi*t)
        d.line([(x, max(y, 300)), (x, 600)], fill=T, width=20)
    # device nodes at both ends of the deck
    for cx in (205, 819):
        d.ellipse([cx-78, 554, cx+78, 710], fill=G)
        d.ellipse([cx-44, 588, cx+44, 676], fill=(8, 10, 16, 255))
    phone(d, 205, 632, 74, 120, fill=W, screen=(8, 10, 16, 255))
    laptop(d, 819, 632, 130, 92, fill=W, screen=(8, 10, 16, 255))
    # packet on deck
    d.ellipse([472, 572, 552, 652], fill=(255, 176, 32, 255))
    return img

logos = [logo1(), logo2(), logo3(), logo4()]
for i, img in enumerate(logos, 1):
    img.save(os.path.join(OUT, f"ym-bridge-logo-{i}.png"))
    img.save(os.path.join(ROOT, "assets", f"logo-{i}.png"))
    print("logo", i, "saved")

# Apply option 1 temporarily everywhere (unified icon).
base = logos[0]
base.resize((256, 256), Image.LANCZOS).save(os.path.join(ROOT, "server", "icon.png"))
sizes = [16, 24, 32, 48, 64, 128, 256]
pngs = []
for s in sizes:
    buf = io.BytesIO(); base.resize((s, s), Image.LANCZOS).save(buf, "PNG"); pngs.append(buf.getvalue())
with open(os.path.join(ROOT, "server", "icon.ico"), "wb") as f:
    f.write(struct.pack("<HHH", 0, 1, len(sizes)))
    off = 6 + 16*len(sizes)
    for s, p in zip(sizes, pngs):
        f.write(struct.pack("<BBBBHHII", s % 256, s % 256, 0, 0, 1, 32, len(p), off)); off += len(p)
    for p in pngs: f.write(p)
# Android launcher densities (replace vector with PNGs)
for folder, px in (("drawable-mdpi", 48), ("drawable-hdpi", 72), ("drawable-xhdpi", 96),
                   ("drawable-xxhdpi", 144), ("drawable-xxxhdpi", 192)):
    dpath = os.path.join(ROOT, "android", "res", folder)
    os.makedirs(dpath, exist_ok=True)
    base.resize((px, px), Image.LANCZOS).save(os.path.join(dpath, "ic_launcher.png"))
vec = os.path.join(ROOT, "android", "res", "drawable", "ic_launcher.xml")
if os.path.exists(vec): os.remove(vec)
print("applied logo 1: server icon.png/.ico + android launcher densities")
