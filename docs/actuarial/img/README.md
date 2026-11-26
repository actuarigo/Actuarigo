# The quick start's pictures

The pictures in the [quick start](../quick_start.md) are made by a browser test from the starter model, at a window of 1280 by 800 pixels. One command, run from the repository's root, makes all five again and writes them here:

```sh
go test -tags 'e2e docshots' ./internal/gui/e2e -run TestQuickStartShots -timeout 20m
```

It needs Chrome or Chromium (`CHROME_PATH` names it when it is not found). It runs the starter's projection and both valuations, which takes a few minutes.
