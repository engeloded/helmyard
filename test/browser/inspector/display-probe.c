#define _POSIX_C_SOURCE 200809L
#include <X11/Xlib.h>
#include <X11/Xutil.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <time.h>

static int64_t nanoseconds(struct timespec t) {
  return (int64_t)t.tv_sec * 1000000000 + t.tv_nsec;
}

static int64_t now(clockid_t clock) {
  struct timespec t;
  if (clock_gettime(clock, &t)) exit(1);
  return nanoseconds(t);
}

// Return only the ruler bit intensity. No screen pixels leave this process.
static unsigned red(XImage* image, int x) {
  unsigned long mask = image->red_mask;
  unsigned long value = XGetPixel(image, x, 0) & mask;
  return (unsigned)(255 * value / mask);
}

int main(int argc, char** argv) {
  // With no rectangle, locate one temporary calibration mark before timing.
  if (argc == 1) {
    Display* d = XOpenDisplay(NULL);
    if (!d) return 1;
    int width = DisplayWidth(d, DefaultScreen(d));
    int height = DisplayHeight(d, DefaultScreen(d));
    XImage* image = XGetImage(d, DefaultRootWindow(d), 0, 0, width, height, AllPlanes, ZPixmap);
    if (!image) return 1;
    int found = 0;
    for (int y = 0; y < height - 10; y++) {
      for (int x = 0; x < width - 40; x++) {
        if ((XGetPixel(image, x, y) & 0xffffff) != 0x71b913 ||
            (XGetPixel(image, x + 20, y) & 0xffffff) != 0xcb2453 ||
            (XGetPixel(image, x + 39, y + 9) & 0xffffff) != 0x2161ec ||
            (x && (XGetPixel(image, x - 1, y) & 0xffffff) == 0x71b913) ||
            (y && (XGetPixel(image, x, y - 1) & 0xffffff) == 0x71b913)) continue;
        printf("%d %d\n", x, y);
        found++;
      }
    }
    XDestroyImage(image);
    XCloseDisplay(d);
    return found == 1 ? 0 : 1;
  }
  if (argc != 4) return 1;
  int x = atoi(argv[1]), y = atoi(argv[2]), width = atoi(argv[3]);
  if (x < 0 || y < 0 || width != 160) return 1;
  Display* d = XOpenDisplay(NULL);
  if (!d) return 1;
  if (x + width > DisplayWidth(d, DefaultScreen(d)) || y >= DisplayHeight(d, DefaultScreen(d))) return 1;
  Window root = DefaultRootWindow(d);
  const int64_t monotonic = now(CLOCK_MONOTONIC);
  const int64_t offset = now(CLOCK_REALTIME) - monotonic;
  int64_t target = monotonic;
  const int64_t deadline = monotonic + INT64_C(10000000000);
  while (now(CLOCK_MONOTONIC) < deadline) {
    int64_t start = now(CLOCK_MONOTONIC);
    XImage* image = XGetImage(d, root, x, y, width, 1, AllPlanes, ZPixmap);
    int64_t end = now(CLOCK_MONOTONIC);
    if (!image || !image->red_mask) return 1;
    int decoded = 0;
    for (int bit = 0; bit < 10; bit++) {
      unsigned level = red(image, (2 * bit + 1) * width / 20);
      if (level > 80 && level < 175) {
        decoded = 0;
        break;
      }
      if (level >= 175) decoded |= (1 << bit);
    }
    XDestroyImage(image);
    int position = decoded >= 512 && decoded < 896 ? (decoded - 512) * 12 : -1;
    printf("%.4f %d %.4f\n", (offset + (start + end) / 2) / 1e6, position, (end - start) / 1e6);
    fflush(stdout);
    target += 1000000000 / 240;
    if (target < end) target = end;
    struct timespec wake = {target / 1000000000, target % 1000000000};
    clock_nanosleep(CLOCK_MONOTONIC, TIMER_ABSTIME, &wake, NULL);
  }
  XCloseDisplay(d);
  return 0;
}
