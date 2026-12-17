// Applies the saved theme before first paint so there is no flash. Dark is the default.
// This is a separate file (not inline) because the Content-Security-Policy forbids inline scripts.
try {
  if (localStorage.getItem("shelfie-theme") === "light") {
    document.documentElement.classList.remove("dark");
  }
} catch (e) {
  /* storage unavailable: stay on the dark default */
}
