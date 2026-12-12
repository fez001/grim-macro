package main

// version is shown in the main window's title and Activity, and must match the
// version information in rsrc_windows_amd64.syso (rsrc_test.go checks).
const version = "v4.8"

// engineVersion is the version the detection last changed in. A tuned
// profile made with another engine asks for a Quick re-check (Tuning tab);
// a release that only changes the window (v4.8) doesn't.
const engineVersion = "v4.7"
