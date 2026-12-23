package main

import (
	"fmt"
	"os"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Draws the dashboard over demo repositories for the README. Run through docs/screenshot.sh.
func TestScreenshot(t *testing.T) {
	out := os.Getenv("GLANCE_SCREENSHOT")
	if out == "" {
		t.Skip("only for docs/screenshot.sh")
	}
	home := tempHome(t)
	write(t, home+"/bin/node", "#!/bin/sh\necho v22.11.0\n")
	t.Setenv("PATH", home+"/bin:"+os.Getenv("PATH"))
	sh(t, home, `
repo() { git init -q -b main "$1.up"; (cd "$1.up"; mkdir -p src; echo "$1" >README.md; printf 'a\nb\n' >src/cart.ts; echo x >src/old-banner.ts; echo x >src/checkout.ts; git add .; git commit -qm 1); git clone -q "$1.up" "code/$1"; }
mkdir code; for r in web-shop api design-system blog infra; do repo $r; done
cd code/web-shop; echo 22 >.nvmrc; git add .; git commit -qm 2; git commit -q --allow-empty -m 3
echo c >>src/cart.ts; echo y >src/checkout.ts; rm src/old-banner.ts; echo new >src/coupons.ts; git add src/coupons.ts; echo todo >notes.md
cd ../design-system; echo 20 >.nvmrc; git add .; git commit -qm 2; echo z >>README.md
cd ../api; git -C ../../api.up commit -q --allow-empty -m 2; git -C ../../api.up commit -q --allow-empty -m 3; git fetch -q
cd ../infra; echo z >>README.md; echo z >main.tf`)
	web, now := home+"/code/web-shop", time.Now()
	var history []entry
	for i, cmd := range []string{"npm test -- cart", "git diff src/cart.ts", "npm run dev", "git switch -c coupons", "npm install zod", "git push origin main", "npx playwright test --headed", "docker compose up -d db", "npm run build && npm run preview"} {
		history = append(history, entry{now.Add(-time.Duration(i*i*i*9) * time.Minute), web, cmd})
	}
	var projects []*project
	for _, name := range []string{"web-shop", "api", "design-system", "blog", "infra"} {
		projects = append(projects, loadProject(home+"/code/"+name))
	}
	m := newModel(home, history, projects, true)
	m.Update(tea.WindowSizeMsg{Width: 96, Height: 24})
	press(m, "tab", "tab", "down")
	if err := os.WriteFile(out, []byte(fmt.Sprint(m.View().Content)), 0o600); err != nil {
		t.Fatal(err)
	}
}
