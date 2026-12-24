/** @type {import('tailwindcss').Config} */
module.exports = {
  content: ["./views/**/*.templ"],
  theme: {
    extend: {
      colors: {
        // Set per theme in css/input.css
        ...Object.fromEntries(
          ["page", "panel", "raised", "line", "muted", "ink", "accent", "on-accent", "danger"].map((c) => [c, `rgb(var(--${c}) / <alpha-value>)`]),
        ),
      },
      fontFamily: { sans: ["Geist", "system-ui", "sans-serif"] },
    },
  },
  plugins: [require("@tailwindcss/forms")],
}
