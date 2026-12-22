"""Make a detailed synthetic print and cut it into a Deep Zoom pyramid (WebP)."""
import math, os, random, sys
from PIL import Image, ImageDraw, ImageFilter

W, H, T = 4096, 5120, 512
out = sys.argv[1]
random.seed(7)
im = Image.new("L", (W, H), 232)
d = ImageDraw.Draw(im)
for y in range(200, H - 200, 14):  # engraved wave lines
    a, p = 8 + 30 * random.random(), random.random() * 6
    d.line([(x, y + a * math.sin(x / 170 + p)) for x in range(200, W - 200, 8)], fill=random.randint(40, 120), width=random.choice([1, 2, 3]))
for _ in range(26000):  # hatching
    x, y, n = random.randrange(250, W - 250), random.randrange(250, H - 250), random.randrange(8, 44)
    d.line([x, y, x + n, y - n // 2], fill=random.randint(20, 90), width=1)
d.rectangle([180, 180, W - 180, H - 180], outline=30, width=6)
for i in range(60):  # fine type to judge sharpness
    d.text((260 + i % 3 * 1200, 260 + i * 76), "test proof %02d  abcdefghij 0123456789" % i, fill=10)
grain = Image.effect_noise((W, H), 28)
im = Image.blend(im, grain, 0.18).convert("RGB")

top = math.ceil(math.log2(max(W, H)))
for level in range(top, 7, -1):
    s = 2 ** (top - level)
    lv = im if s == 1 else im.resize((math.ceil(W / s), math.ceil(H / s)), Image.LANCZOS)
    os.makedirs(f"{out}/t/{level}", exist_ok=True)
    for r in range(math.ceil(lv.height / T)):
        for c in range(math.ceil(lv.width / T)):
            lv.crop((c * T, r * T, min((c + 1) * T, lv.width), min((r + 1) * T, lv.height))).save(f"{out}/t/{level}/{c}_{r}.webp", quality=72)
