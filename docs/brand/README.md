# GoSpot brand assets

**EN** | [RU](README.ru.md)

The GoSpot mark is a hotspot with an antenna sending radio waves. It is our
own drawing; it contains no third-party marks.

| File | Use |
| --- | --- |
| [`icon.svg`](icon.svg), [`icon.png`](icon.png) | Square icon (512 × 512) — avatars, favicons, the README header. Has its own background, so it works on light and dark pages. |
| [`logo.svg`](logo.svg) | Icon and wordmark for light backgrounds |
| [`logo-dark.svg`](logo-dark.svg) | Icon and wordmark for dark backgrounds |
| [`render.py`](render.py) | Renders all of the above and the 1280 × 640 social previews |

The social preview of each GoSpot repository is `.github/social-preview.png`
in that repository. GitHub does not read it from there: upload it in the
repository's *Settings → General → Social preview*.

## Colours

| Name | Hex | Where |
| --- | --- | --- |
| Blue | `#0f4c81` | icon gradient start, social preview background |
| Teal | `#12a39a` | icon gradient end, accents |
| Amber | `#ffb020` | antenna tip and status LED |
| Ink | `#0b2a4a` | wordmark on light backgrounds |
| Snow | `#eef5fb` | wordmark on dark backgrounds |

The wordmark is set in Noto Sans Bold and stored as outlines, so the SVGs
need no fonts.

## Rebuilding

```sh
sudo apt install python3-cairo fonts-noto-core librsvg2-bin
python3 docs/brand/render.py /tmp/gospot-brand
```

Copy the files you changed back here, and each `social-<repo>.png` to
`.github/social-preview.png` of that repository.
