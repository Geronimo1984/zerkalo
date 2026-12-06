"""Иконка ZERKALO: хромированная Z на тёмном шлифованном металле и её зелёное отражение.

Запуск: python3 assets/make_icon.py  → assets/icon.png (1024), icon.icns, icon.ico.
"""
import os
import random
import subprocess
import tempfile

from PIL import Image, ImageChops, ImageDraw, ImageFilter, ImageFont

HERE = os.path.dirname(os.path.abspath(__file__))
S = 1024
FONT = "/System/Library/Fonts/Supplemental/Arial Black.ttf"


def vgrad(w, h, stops):
    """Вертикальный градиент по списку (позиция 0..1, (r, g, b))."""
    img = Image.new("RGB", (w, h))
    px = img.load()
    for y in range(h):
        t = y / (h - 1)
        for i in range(len(stops) - 1):
            p0, c0 = stops[i]
            p1, c1 = stops[i + 1]
            if p0 <= t <= p1:
                k = (t - p0) / (p1 - p0) if p1 > p0 else 0
                c = tuple(int(c0[j] + (c1[j] - c0[j]) * k) for j in range(3))
                break
        for x in range(w):
            px[x, y] = c
    return img


def rounded_mask(w, h, r):
    m = Image.new("L", (w, h), 0)
    ImageDraw.Draw(m).rounded_rectangle((0, 0, w - 1, h - 1), r, fill=255)
    return m


def letter_mask(size, text="Z", font_size=600, skew=0.18):
    """Маска буквы с наклоном, как у логотипа в окне."""
    font = ImageFont.truetype(FONT, font_size)
    m = Image.new("L", (size, size), 0)
    d = ImageDraw.Draw(m)
    box = d.textbbox((0, 0), text, font=font)
    w, h = box[2] - box[0], box[3] - box[1]
    d.text(((size - w) / 2 - box[0], (size - h) / 2 - box[1]), text, font=font, fill=255)
    # наклон вправо (курсив)
    return m.transform(m.size, Image.AFFINE, (1, skew, -skew * size / 2, 0, 1, 0), Image.BICUBIC)


def main():
    random.seed(7)
    pad, box, radius = 100, 824, 185

    # --- корпус: тёмный металл со шлифовкой ---
    body = vgrad(box, box, [(0, (88, 96, 106)), (0.45, (40, 45, 51)), (1, (22, 25, 28))])
    brush = Image.new("L", (box, box), 0)
    bd = ImageDraw.Draw(brush)
    for y in range(box):
        bd.line((0, y, box, y), fill=random.randint(0, 22))
    brush = brush.filter(ImageFilter.GaussianBlur(0.6))
    body = ImageChops.add(body, Image.merge("RGB", (brush, brush, brush)))

    # фаска: светлый край сверху-слева, тёмный снизу-справа (разность масок со сдвигом)
    base = rounded_mask(box, box, radius)
    def shifted(dx, dy):
        return ImageChops.offset(base, dx, dy)
    hi = ImageChops.subtract(base, shifted(8, 8)).filter(ImageFilter.GaussianBlur(2))
    lo = ImageChops.subtract(base, shifted(-8, -8)).filter(ImageFilter.GaussianBlur(2))
    body.paste(Image.new("RGB", (box, box), (170, 180, 190)), (0, 0), hi.point(lambda v: int(v * 0.8)))
    body.paste(Image.new("RGB", (box, box), (6, 7, 8)), (0, 0), lo.point(lambda v: int(v * 0.9)))
    bev = ImageDraw.Draw(body)

    # винты по углам, как у панели инсталлятора
    for cx, cy in ((120, 120), (box - 120, 120), (120, box - 120), (box - 120, box - 120)):
        bev.ellipse((cx - 22, cy - 22, cx + 22, cy + 22), fill=(30, 34, 38), outline=(120, 130, 140), width=3)
        bev.line((cx - 13, cy + 8, cx + 13, cy - 8), fill=(140, 150, 160), width=5)

    # --- линия зеркала ---
    horizon = 520
    glow = Image.new("L", (box, box), 0)
    ImageDraw.Draw(glow).rectangle((90, horizon - 3, box - 90, horizon + 3), fill=255)
    glow = glow.filter(ImageFilter.GaussianBlur(14))
    green = Image.new("RGB", (box, box), (61, 255, 122))
    body.paste(green, (0, 0), glow.point(lambda v: int(v * 0.8)))
    ImageDraw.Draw(body).line((110, horizon, box - 110, horizon), fill=(160, 255, 190), width=4)

    # --- хромированная Z над линией ---
    lm = letter_mask(box, font_size=560)
    bbox = lm.getbbox()
    lm = lm.crop(bbox)
    lw, lh = lm.size
    scale = 0.72 * box / max(lw, lh * 1.6)
    lm = lm.resize((int(lw * scale), int(lh * scale)), Image.LANCZOS)
    lw, lh = lm.size
    x0, y0 = (box - lw) // 2, horizon - lh - 14

    chrome = vgrad(lw, lh, [(0, (255, 255, 255)), (0.38, (185, 196, 204)), (0.5, (62, 71, 80)),
                            (0.68, (159, 176, 189)), (1, (233, 242, 247))])
    shadow = Image.new("L", (box, box), 0)
    shadow.paste(lm, (x0 + 10, y0 + 12))
    shadow = shadow.filter(ImageFilter.GaussianBlur(6))
    body.paste(Image.new("RGB", (box, box), (0, 0, 0)), (0, 0), shadow.point(lambda v: int(v * 0.85)))
    body.paste(chrome, (x0, y0), lm)
    edge = lm.filter(ImageFilter.FIND_EDGES).point(lambda v: 255 if v > 40 else 0)
    body.paste(Image.new("RGB", (lw, lh), (20, 24, 28)), (x0, y0), edge.point(lambda v: int(v * 0.6)))

    # --- отражение: перевёрнутая и сплюснутая Z, зелёная, тает книзу, с рябью ---
    rh = int(lh * 0.55)
    refl = lm.transpose(Image.FLIP_TOP_BOTTOM).resize((lw, rh), Image.LANCZOS)
    fade = vgrad(lw, rh, [(0, (170, 170, 170)), (0.6, (40, 40, 40)), (1, (0, 0, 0))]).convert("L")
    stripes = Image.new("L", (lw, rh), 255)
    sd = ImageDraw.Draw(stripes)
    for y in range(6, rh, 12):
        sd.line((0, y, lw, y), fill=70, width=3)
    refl_mask = ImageChops.multiply(ImageChops.multiply(refl, fade), stripes)
    refl_col = vgrad(lw, rh, [(0, (90, 255, 150)), (1, (20, 130, 65))])
    body.paste(refl_col, (x0, horizon + 12), refl_mask)

    # --- сборка с тенью ---
    out = Image.new("RGBA", (S, S), (0, 0, 0, 0))
    sh = Image.new("L", (S, S), 0)
    ImageDraw.Draw(sh).rounded_rectangle((pad, pad + 14, pad + box, pad + box + 14), radius, fill=150)
    sh = sh.filter(ImageFilter.GaussianBlur(18))
    out.paste(Image.new("RGBA", (S, S), (0, 0, 0, 255)), (0, 0), sh)
    out.paste(body.convert("RGBA"), (pad, pad), rounded_mask(box, box, radius))
    rim = ImageDraw.Draw(out)
    rim.rounded_rectangle((pad, pad, pad + box - 1, pad + box - 1), radius, outline=(6, 7, 8, 255), width=3)

    png = os.path.join(HERE, "icon.png")
    out.save(png)
    out.save(os.path.join(HERE, "..", "desktop", "appicon.png"))  # для иконки в Dock

    # .icns через iconutil
    with tempfile.TemporaryDirectory() as tmp:
        iset = os.path.join(tmp, "icon.iconset")
        os.mkdir(iset)
        for sz in (16, 32, 128, 256, 512):
            out.resize((sz, sz), Image.LANCZOS).save(os.path.join(iset, f"icon_{sz}x{sz}.png"))
            out.resize((sz * 2, sz * 2), Image.LANCZOS).save(os.path.join(iset, f"icon_{sz}x{sz}@2x.png"))
        subprocess.run(["iconutil", "-c", "icns", iset, "-o", os.path.join(HERE, "icon.icns")], check=True)

    # .ico для Windows: на маленьких размерах убираем поля, иначе значок мелкий
    tight = out.crop((pad - 10, pad - 10, pad + box + 10, pad + box + 24))
    tight.save(os.path.join(HERE, "icon.ico"), sizes=[(16, 16), (24, 24), (32, 32), (48, 48), (64, 64), (128, 128), (256, 256)])
    print("готово:", png)


if __name__ == "__main__":
    main()
