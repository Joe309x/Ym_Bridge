#!/usr/bin/env python3
"""Draw the TextBridge bridge icon: icon.png (256) + icon.ico (multi-size).
Run from server/: python3 tools/make_icon.py  (needs Pillow)"""
import io, struct
from PIL import Image, ImageDraw

S = 1024
img = Image.new("RGBA", (S, S), (0, 0, 0, 0))
d = ImageDraw.Draw(img)
# rounded-square background with vertical teal gradient
top, bot = (0, 150, 136), (0, 77, 92)
grad = Image.new("RGBA", (1, S))
for y in range(S):
    t = y / S
    grad.putpixel((0, y), tuple(int(top[i] + (bot[i]-top[i])*t) for i in range(3)) + (255,))
mask = Image.new("L", (S, S), 0)
ImageDraw.Draw(mask).rounded_rectangle([8, 8, S-8, S-8], radius=210, fill=255)
img.paste(grad.resize((S, S)), (0, 0), mask)
d = ImageDraw.Draw(img)
W = (255, 255, 255, 255); C = (178, 235, 242, 255)
deck_y = 640
# suspension cables (parabola-ish polylines) between tower tops
import math
def cable(x0, x1, ytop, ysag):
    pts = []
    for i in range(61):
        t = i/60; x = x0 + (x1-x0)*t
        y = ytop + (ysag-ytop) * (1 - (2*t-1)**2)
        pts.append((x, y))
    d.line(pts, fill=C, width=34, joint="curve")
d.line([(110, 640), (360, 300)], fill=C, width=34)  # left approach
cable(360, 664, 300, 560)   # main span sag
d.line([(664, 300), (914, 640)], fill=C, width=34)  # right approach
# hangers
for x in range(420, 640, 55):
    t = (x-360)/304; y = 300 + 260*(1-(2*t-1)**2)
    d.line([(x, y), (x, deck_y)], fill=C, width=20)
# towers
for tx in (360, 664):
    d.rounded_rectangle([tx-42, 250, tx+42, 760], radius=36, fill=W)
    d.rounded_rectangle([tx-20, 430, tx+20, 560], radius=18, fill=(0, 105, 110, 255))
# deck
d.rounded_rectangle([90, deck_y-34, 934, deck_y+34], radius=34, fill=W)
# water waves
for wy, phase in ((800, 0), (880, 40)):
    pts = [(x, wy + 26*math.sin((x+phase)/95)) for x in range(150, 890, 10)]
    d.line(pts, fill=C, width=30, joint="curve")
base = img.resize((256, 256), Image.LANCZOS)
base.save("icon.png")
sizes = [16, 24, 32, 48, 64, 128, 256]
pngs = []
for s in sizes:
    buf = io.BytesIO()
    img.resize((s, s), Image.LANCZOS).save(buf, "PNG")
    pngs.append(buf.getvalue())
with open("icon.ico", "wb") as f:
    f.write(struct.pack("<HHH", 0, 1, len(sizes)))
    off = 6 + 16*len(sizes)
    for s, p in zip(sizes, pngs):
        f.write(struct.pack("<BBBBHHII", s % 256, s % 256, 0, 0, 1, 32, len(p), off))
        off += len(p)
    for p in pngs:
        f.write(p)
print("icon.png + icon.ico written", sizes)
