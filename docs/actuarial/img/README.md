# The quick start's pictures

The [quick start](../quick_start.md) pictures show the starter model in a window 1280 by 800 points, taken at twice the pixel density (2560 by 1600 pixels). The US statutory Results picture uses a taller window, 1280 by 1080 points, to show both the close and the VM-20 group rows. This browser test regenerates all five pictures at one pixel per point and the standard window size from the repository root.

```sh
go test -tags 'e2e docshots' ./internal/gui/e2e -run TestQuickStartShots -timeout 20m
```

It needs Chrome or Chromium (`CHROME_PATH` names it when it is not found). It runs the starter's projection and the US statutory and Bermuda EBS valuations.

Last reviewed: 2026-12-15, 0.3.0.
