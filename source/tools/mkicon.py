"""Make spawn.ico (the program's icon) from a picture: the middle square of
it at 16-256 px. Frames up to 128 px are 32-bit bitmaps, 256 px is PNG, as
Windows' own icons are. Then `go run ./tools/mkrsrc spawn.ico
rsrc_windows_amd64.syso` puts it in the .exe.

    python3 tools/mkicon.py picture.png spawn.ico
"""
import io
import struct
import sys

from PIL import Image

SIZES = [16, 20, 24, 32, 40, 48, 64, 128, 256]


def bmp_frame(im):
    s = im.width
    px = im.convert("RGBA").transpose(Image.FLIP_TOP_BOTTOM).tobytes("raw", "BGRA")
    row = ((s + 31) // 32) * 4  # 1-bit mask rows, padded to 32 bits
    mask = bytearray(row * s)    # all 0: alpha decides
    hdr = struct.pack("<IiiHHIIiiII", 40, s, 2 * s, 1, 32, 0, len(px) + len(mask), 0, 0, 0, 0)
    return hdr + px + bytes(mask)


def main(src, dst):
    im = Image.open(src).convert("RGBA")
    side = min(im.size)
    x0, y0 = (im.width - side) // 2, (im.height - side) // 2
    sq = im.crop((x0, y0, x0 + side, y0 + side))
    frames = []
    for s in SIZES:
        f = sq.resize((s, s), Image.LANCZOS)
        if s >= 256:
            b = io.BytesIO()
            f.save(b, "PNG", optimize=True)
            frames.append((s, b.getvalue()))
        else:
            frames.append((s, bmp_frame(f)))
    out = struct.pack("<HHH", 0, 1, len(frames))
    off = 6 + 16 * len(frames)
    for s, data in frames:
        out += struct.pack("<BBBBHHII", s % 256, s % 256, 0, 0, 1, 32, len(data), off)
        off += len(data)
    out += b"".join(d for _, d in frames)
    open(dst, "wb").write(out)


if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2])
