#!/usr/bin/env python3
"""Render *mock* UI previews (not real Windows/Android screenshots).

Shows joe the shape of the laptop window (previous approved layout,
soft rounded corners, tray menu) and the phone app (rounded cards,
rounded progress, persistent transfer notification) before he tries
the real builds. Output PNGs go to ~/workspace/your_files/.
"""
import os
import random

from PIL import Image, ImageDraw, ImageFont

AR = "/usr/share/fonts/truetype/noto/NotoSansArabic-Regular.ttf"
ARB = "/usr/share/fonts/truetype/noto/NotoSansArabic-Bold.ttf"
OUT = os.path.expanduser("~/workspace/your_files")
LOGO = os.path.expanduser("~/workspace/text-bridge/assets/logo-1.png")


def font(size, bold=False):
    return ImageFont.truetype(ARB if bold else AR, size)


def text(d, xy, s, size=24, color=(30, 30, 30), bold=False, anchor="ra"):
    d.text(xy, s, font=font(size, bold), fill=color, anchor=anchor,
           direction="rtl", language="ar")


def rr(d, box, radius, fill, outline=None, width=1):
    d.rounded_rectangle(box, radius=radius, fill=fill, outline=outline,
                        width=width)


def fake_qr(d, box):
    x0, y0, x1, y1 = box
    rr(d, box, 18, (255, 255, 255), (200, 210, 210), 2)
    n, pad = 25, 22
    cell = (x1 - x0 - 2 * pad) / n
    rnd = random.Random(42)
    for i in range(n):
        for j in range(n):
            if rnd.random() < 0.42:
                d.rectangle([x0 + pad + i * cell, y0 + pad + j * cell,
                             x0 + pad + (i + 1) * cell,
                             y0 + pad + (j + 1) * cell], fill=(20, 30, 30))
    for cx, cy in [(x0 + pad, y0 + pad), (x1 - pad - 7 * cell, y0 + pad),
                   (x0 + pad, y1 - pad - 7 * cell)]:
        d.rectangle([cx, cy, cx + 7 * cell, cy + 7 * cell], fill=(20, 30, 30))
        d.rectangle([cx + cell, cy + cell, cx + 6 * cell, cy + 6 * cell],
                    fill=(255, 255, 255))
        d.rectangle([cx + 2 * cell, cy + 2 * cell, cx + 5 * cell,
                     cy + 5 * cell], fill=(20, 30, 30))


def banner(d, w, label):
    rr(d, [18, 14, 18 + 560, 62], 24, (255, 193, 7))
    text(d, (18 + 540, 38), label, 24, (60, 40, 0), True, "rm")


def laptop():
    W, H = 1360, 1120
    img = Image.new("RGB", (W, H), (210, 224, 228))
    d = ImageDraw.Draw(img)
    # window
    rr(d, [30, 80, W - 30, 990], 26, (244, 247, 247), (160, 175, 180), 2)
    # header band, rounded
    rr(d, [46, 96, W - 46, 168], 20, (0, 121, 107))
    logo = Image.open(LOGO).convert("RGBA").resize((52, 52))
    img.paste(logo, (W - 118, 106), logo)
    # header exactly like the real window: title (exact name) on the
    # right, connection status on the left, no settings button
    text(d, (W - 132, 132), "جسر النصوص والملفات", 30,
         (255, 255, 255), True, "rm")
    d.text((W - 520, 132), "Ym_Bridge —",
           font=ImageFont.truetype(
               "/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf", 28),
           fill=(255, 255, 255), anchor="rm")
    text(d, (70, 132), "الموبايل متصل", 25, (255, 255, 255), True, "lm")
    # QR panel (right in RTL)
    text(d, (W - 80, 198), "امسح الكود بالموبايل للربط", 26, (0, 77, 64), True, "rm")
    fake_qr(d, [W - 380, 220, W - 80, 520])
    text(d, (W - 230, 552), "كود الربط: ٣دب دس ف", 28, (30, 30, 30), True, "mm")
    text(d, (W - 230, 592), "العنوان الأرجح على شبكة الهوت سبوت", 20,
         (90, 90, 90), False, "mm")
    text(d, (W - 230, 632), "الهوت سبوت من الموبايل", 20,
         (90, 90, 90), False, "mm")
    # history + preview (left)
    text(d, (930, 198), "السجل - نصوص وملفات", 26, (0, 77, 64), True, "rm")
    rr(d, [70, 220, 930, 420], 18, (255, 255, 255), (190, 200, 200), 2)
    rows = ["نص مثبّت من الموبايل - ١١:٤١",
            "ملف: فيديو كبير - ٥٢ ميجا - الموبايل",
            "نص من اللاب - ١١:٣٧"]
    for i, row in enumerate(rows):
        if i == 1:
            rr(d, [84, 272 + i * 52, 916, 272 + i * 52 + 46], 14,
               (224, 242, 238))
        text(d, (900, 295 + i * 52), row, 23, (30, 30, 30), i == 1, "rm")
    text(d, (930, 454), "معاينة العنصر المحدد", 24, (0, 77, 64), True, "rm")
    rr(d, [70, 476, 930, 586], 18, (255, 255, 255), (190, 200, 200), 2)
    text(d, (900, 506), "فيديو كبير - ٥٢ ميجا - من الموبايل", 23)
    text(d, (900, 546), "المكان على اللاب: مجلد التنزيلات", 21,
         (90, 90, 90))
    # one button row, all rounded
    labels = ["نسخ", "تثبيت أو إلغاء", "فتح الملف", "فتح مجلده", "حذف", "حذف الكل"]
    x = 930
    for lab in labels:
        w = 118 if len(lab) < 8 else 150
        rr(d, [x - w, 606, x, 656], 16, (255, 255, 255), (170, 185, 185), 2)
        text(d, (x - w / 2, 631), lab, 21, (30, 30, 30), False, "mm")
        x -= w + 12
    # composer
    rr(d, [70, 676, W - 70, 752], 18, (255, 255, 255), (190, 200, 200), 2)
    text(d, (W - 100, 714), "اكتب نص هنا", 24, (130, 130, 130), False, "rm")
    # send / attach row
    for lab, w, fill, col in [("إرسال النص للموبايل", 270, (0, 121, 107),
                               (255, 255, 255)),
                              ("إرفاق ملفات", 190, (255, 255, 255), (30, 30, 30)),
                              ("إرسال مجلد مضغوط", 250, (255, 255, 255),
                               (30, 30, 30))]:
        rr(d, [x2 := W - 70 - w, 768, W - 70, 820], 16, fill,
           (170, 185, 185), 2)
        text(d, ((x2 + W - 70) / 2, 794), lab, 22, col, True, "mm")
        W -= w + 14
    W = 1360
    # progress, fully rounded
    text(d, (W - 70, 844), "بينقل فيديو كبير من الموبايل للاب: ٦٢٪",
         22, (90, 90, 90), False, "rm")
    rr(d, [70, 868, W - 70, 888], 10, (220, 228, 228))
    rr(d, [70, 868, 70 + int((W - 140) * 0.62), 888], 10, (0, 150, 136))
    text(d, (W - 70, 934), "مجلد حفظ الملفات المستلمة: التنزيلات", 22,
         (90, 90, 90), False, "rm")
    rr(d, [70, 912, 300, 962], 16, (255, 255, 255), (170, 185, 185), 2)
    text(d, (185, 937), "فتح مجلد الحفظ", 21, (30, 30, 30), False, "mm")
    # tray inset
    rr(d, [760, H - 100, W - 30, H - 18], 20, (38, 44, 52))
    img.paste(logo.resize((40, 40)), (W - 92, H - 80), logo.resize((40, 40)))
    text(d, (W - 112, H - 58), "علبة النظام: تشغيل تاني يفتح نفس النافذة",
         23, (255, 255, 255), True, "rm")
    rr(d, [70, H - 100, 720, H - 18], 20, (255, 255, 255), (170, 185, 185), 2)
    text(d, (690, H - 58), "كليك يمين على الأيقونة: فتح البرنامج أو خروج", 23,
         (30, 30, 30), False, "rm")
    banner(d, W, "معاينة شكلية - مش لقطة حقيقية من ويندوز")
    img.save(os.path.join(OUT, "Ym_Bridge-preview-laptop.png"))


def mobile():
    W, H = 760, 1340
    img = Image.new("RGB", (W, H), (14, 17, 25))
    d = ImageDraw.Draw(img)
    # persistent notification card
    rr(d, [28, 84, W - 28, 212], 28, (38, 44, 58))
    logo = Image.open(LOGO).convert("RGBA").resize((54, 54))
    img.paste(logo, (W - 104, 104), logo)
    text(d, (W - 124, 118), "نقل شغال في الخلفية", 27, (242, 244, 255),
         True, "rm")
    text(d, (W - 124, 158), "بيبعت للاب: فيديو كبير - تقدر تطلع والنقل يكمل",
         22, (180, 188, 205), False, "rm")
    rr(d, [56, 184, W - 56, 200], 8, (52, 60, 78))
    rr(d, [56, 184, 56 + int((W - 112) * 0.62), 200], 8, (91, 140, 255))
    # header
    img.paste(logo.resize((64, 64)), (W - 104, 244), logo.resize((64, 64)))
    text(d, (W - 124, 276), "نصوص وملفات بين الموبايل واللاب",
         23, (154, 163, 184), False, "rm")
    rr(d, [36, 244, 156, 308], 20, (35, 43, 66))
    text(d, (96, 276), "الإعدادات", 24, (255, 255, 255), False, "mm")
    # status pill
    rr(d, [36, 332, W - 36, 398], 33, (26, 32, 51), (44, 53, 82), 2)
    d.ellipse([W - 82, 354, W - 60, 376], fill=(52, 211, 153))
    text(d, (W - 96, 365), "متصل باللاب", 25,
         (242, 244, 255), True, "rm")
    # scan button
    rr(d, [36, 422, W - 36, 512], 26, (91, 140, 255))
    text(d, (W / 2, 467), "مسح الكود من اللاب - اتصال تلقائي", 29,
         (255, 255, 255), True, "mm")
    # composer card
    rr(d, [36, 540, W - 36, 820], 30, (26, 32, 51), (44, 53, 82), 2)
    rr(d, [60, 566, W - 60, 678], 24, (35, 43, 66), (44, 53, 82), 2)
    text(d, (W - 88, 622), "اكتب أو الصق النص هنا", 26, (154, 163, 184),
         False, "rm")
    rr(d, [270, 702, W - 60, 790], 24, (91, 140, 255))
    text(d, ((270 + W - 60) / 2, 746), "إرسال", 28, (255, 255, 255),
         True, "mm")
    rr(d, [60, 702, 250, 790], 24, (35, 43, 66))
    text(d, (155, 746), "إرفاق", 26, (242, 244, 255), True, "mm")
    # transfer card with rounded progress
    text(d, (W - 36, 864), "ملفات بتتبعت", 27, (242, 244, 255), True, "rm")
    rr(d, [36, 892, W - 36, 1064], 30, (26, 32, 51), (44, 53, 82), 2)
    text(d, (W - 64, 928), "فيديو كبير", 27, (242, 244, 255), True,
         "rm")
    rr(d, [64, 962, W - 64, 982], 10, (35, 43, 66))
    rr(d, [64, 962, 64 + int((W - 128) * 0.62), 982], 10, (91, 140, 255))
    text(d, (W - 64, 1018), "٦٢٪ - ٣٢ ميجا من ٥٢ ميجا - بيكمل في الخلفية",
         23, (154, 163, 184), False, "rm")
    # history card
    text(d, (W - 36, 1114), "السجل", 27, (242, 244, 255), True, "rm")
    rr(d, [36, 1140, W - 36, 1296], 30, (26, 32, 51), (44, 53, 82), 2)
    text(d, (W - 64, 1178), "من الموبايل - نص مثبّت", 24,
         (154, 163, 184), False, "rm")
    text(d, (W - 64, 1232), "كل العناصر بزوايا مدوّرة ناعمة", 27,
         (242, 244, 255), False, "rm")
    banner(d, W, "معاينة شكلية - مش لقطة حقيقية من أندرويد")
    img.save(os.path.join(OUT, "ym-bridge-preview-mobile.png"))


if __name__ == "__main__":
    os.makedirs(OUT, exist_ok=True)
    laptop()
    mobile()
    print("previews written to", OUT)
