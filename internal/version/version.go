package version

// AppVersion is the single source of truth for the application version.
// Update it on every release, together with info.productVersion in
// wails.json (the version Windows and macOS show for the program file). A
// test fails when the two differ.
const AppVersion = "0.15.2"
