// Setup turns the template into a new app: run it once in a repository made from the template,
//
//	go run ./.setup
//
// It asks for the app's name, publisher, contact, prefix and number series (or takes them as
// flags: go run ./.setup -help), gives the app a new id, renames the template's example to the
// prefix, moves its numbers into the series, sets the Go module path from the repository's
// GitHub address and removes itself. Commit the result.
package main

import (
	"bufio"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// The template's values the setup replaces
const (
	templateID        = "3f9d6c2a-8b4e-4c1f-9a7d-2e5b8c0f4a61"
	templateName      = "My App"
	templatePublisher = "My Company"
	templateContact   = "https://example.com/contact"
	templatePrefix    = "myapp"
	templateModule    = "example.com/myapp"
	templateSeries    = 50000
	seriesSize        = 100
)

// Options are the new app's values
type Options struct {
	Name, Publisher, Contact, Prefix, Module string
	Series                                   int
	ID                                       string // blank: a new one
}

var (
	prefixPattern = regexp.MustCompile(`^[a-z][a-z0-9]{1,9}$`)
	// a number of the template's series (50000–50099) in a file or file name
	numberPattern = regexp.MustCompile(`\b500[0-9]{2}\b`)
	// the setup section of README.md
	readmeSetup = regexp.MustCompile(`(?s)<!-- setup:start -->.*?<!-- setup:end -->\n*`)
)

func main() {
	dir := flag.String("dir", ".", "the repository made from the template")
	opts := Options{}
	flag.StringVar(&opts.Name, "name", "", "the app's name, as users see it (e.g. Delivery Planning)")
	flag.StringVar(&opts.Publisher, "publisher", "", "who publishes the app (your company)")
	flag.StringVar(&opts.Contact, "contact", "", "a web address or e-mail for the app (default: the repository)")
	flag.StringVar(&opts.Prefix, "prefix", "", "the start of the app's own names: 2–10 lower case letters and digits, starting with a letter")
	flag.IntVar(&opts.Series, "series", 0, "the first number of the app's objects and fields (100 numbers from it; default 50000)")
	flag.StringVar(&opts.Module, "module", "", "the Go module path (default: github.com/<owner>/<repository> from the git remote)")
	keep := flag.Bool("keep", false, "keep the setup program afterwards")
	flag.Parse()

	err := run(*dir, opts, *keep)
	if err != nil {
		fmt.Fprintln(os.Stderr, "setup:", err)
		os.Exit(1)
	}
}

func run(dir string, opts Options, keep bool) error {
	data, err := os.ReadFile(filepath.Join(dir, "application.yaml"))
	if err != nil {
		return err
	}
	if !strings.Contains(string(data), templateID) {
		return errors.New("this app is set up already (application.yaml has its own id)")
	}
	repo := gitHubRepository(dir)
	err = ask(&opts, repo)
	if err != nil {
		return err
	}
	err = opts.check()
	if err != nil {
		return err
	}
	if opts.ID == "" {
		opts.ID = newGUID()
	}
	err = Apply(dir, opts)
	if err != nil {
		return err
	}
	if !keep {
		err = os.RemoveAll(filepath.Join(dir, ".setup"))
		if err != nil {
			return err
		}
	}
	fmt.Printf("\n%s is set up: id %s, prefix %s, numbers %d–%d, module %s.\n", opts.Name, opts.ID, opts.Prefix, opts.Series, opts.Series+seriesSize-1, opts.Module)
	fmt.Println("Look through the changes, then commit them: git add -A && git commit -m \"chore: set up the app\"")
	return nil
}

// ask fills in what the flags did not give: asked on a terminal, else the defaults
func ask(opts *Options, repo string) error {
	defaults := Options{
		Name:      titleFromRepository(repo),
		Publisher: "",
		Contact:   "",
		Module:    templateModule,
		Series:    templateSeries,
	}
	if repo != "" {
		defaults.Contact = "https://" + repo
		defaults.Module = repo
	}
	interactive := isTerminal(os.Stdin)
	in := bufio.NewReader(os.Stdin)
	question := func(value *string, label, def string) error {
		if *value != "" {
			return nil
		}
		if !interactive {
			*value = def
			return nil
		}
		if def != "" {
			fmt.Printf("%s [%s]: ", label, def)
		} else {
			fmt.Printf("%s: ", label)
		}
		line, err := in.ReadString('\n')
		if err != nil && line == "" {
			return err
		}
		line = strings.TrimSpace(line)
		if line == "" {
			line = def
		}
		*value = line
		return nil
	}
	err := question(&opts.Name, "The app's name", defaults.Name)
	if err != nil {
		return err
	}
	err = question(&opts.Publisher, "Publisher (your company)", defaults.Publisher)
	if err != nil {
		return err
	}
	err = question(&opts.Contact, "Contact (web address or e-mail)", defaults.Contact)
	if err != nil {
		return err
	}
	err = question(&opts.Prefix, "Prefix (2–10 lower case letters and digits)", prefixFromName(opts.Name))
	if err != nil {
		return err
	}
	if opts.Series == 0 {
		series := ""
		err = question(&series, "First object and field number (100 numbers from it)", strconv.Itoa(defaults.Series))
		if err != nil {
			return err
		}
		opts.Series, err = strconv.Atoi(series)
		if err != nil {
			return fmt.Errorf("the first number %q is not a number", series)
		}
	}
	return question(&opts.Module, "Go module path", defaults.Module)
}

func (o Options) check() error {
	switch {
	case strings.TrimSpace(o.Name) == "":
		return errors.New("the app needs a name")
	case strings.TrimSpace(o.Publisher) == "":
		return errors.New("the app needs a publisher")
	case !prefixPattern.MatchString(o.Prefix):
		return fmt.Errorf("the prefix %q must be 2–10 lower case letters and digits, starting with a letter", o.Prefix)
	case o.Series < 50000 || o.Series+seriesSize-1 > 99999:
		return fmt.Errorf("the first number %d must be between 50000 and %d: lower numbers belong to the base application", o.Series, 99999-seriesSize+1)
	case o.Module == "" || strings.ContainsAny(o.Module, " \t"):
		return fmt.Errorf("the module path %q is not valid", o.Module)
	}
	return nil
}

// Apply writes the new app's values into the template's files and renames its numbered files
func Apply(dir string, o Options) error {
	upper := strings.ToUpper(o.Prefix)
	title := strings.ToUpper(o.Prefix[:1]) + o.Prefix[1:]
	replacer := strings.NewReplacer(
		templateID, o.ID,
		templateModule, o.Module,
		templateContact, o.Contact,
		templateName, o.Name,
		templatePublisher, o.Publisher,
		strings.ToUpper(templatePrefix), upper,
		"Myapp", title, // Go field names (Myapp_delivery_zone_code)
		templatePrefix, o.Prefix,
	)
	offset := o.Series - templateSeries
	renumber := func(s string) string {
		return numberPattern.ReplaceAllStringFunc(s, func(n string) string {
			v, _ := strconv.Atoi(n)
			return strconv.Itoa(v + offset)
		})
	}

	var renames [][2]string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			// .claude: the agent skill, with an example app of its own
			if p != dir && (d.Name() == ".git" || d.Name() == ".setup" || d.Name() == ".claude") {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		text := string(data)
		changed := replacer.Replace(text)
		if isNumbered(p) {
			changed = renumber(changed)
		}
		if filepath.Base(p) == "README.md" {
			changed = readmeSetup.ReplaceAllString(changed, "")
		}
		if changed != text {
			info, err := d.Info()
			if err != nil {
				return err
			}
			err = os.WriteFile(p, []byte(changed), info.Mode().Perm())
			if err != nil {
				return err
			}
		}
		base := filepath.Base(p)
		newBase := renumber(replacer.Replace(base))
		if newBase != base {
			renames = append(renames, [2]string{p, filepath.Join(filepath.Dir(p), newBase)})
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, r := range renames {
		err = os.Rename(r[0], r[1])
		if err != nil {
			return err
		}
	}
	return nil
}

// isNumbered: files whose numbers are the app's (the definitions, the Go code, the manifest)
func isNumbered(p string) bool {
	switch filepath.Ext(p) {
	case ".yaml", ".go", ".json", ".md":
		return !strings.Contains(filepath.ToSlash(p), "/.github/")
	}
	return false
}

// gitHubRepository: github.com/<owner>/<repository> of the git remote origin, or ""
func gitHubRepository(dir string) string {
	out, err := exec.Command("git", "-C", dir, "remote", "get-url", "origin").Output()
	if err != nil {
		return ""
	}
	return repositoryFromURL(strings.TrimSpace(string(out)))
}

func repositoryFromURL(url string) string {
	url = strings.TrimSuffix(url, ".git")
	for _, start := range []string{"https://github.com/", "http://github.com/", "git@github.com:", "ssh://git@github.com/"} {
		if strings.HasPrefix(url, start) {
			parts := strings.Split(strings.TrimPrefix(url, start), "/")
			if len(parts) == 2 && parts[0] != "" && parts[1] != "" {
				return "github.com/" + strings.ToLower(parts[0]) + "/" + parts[1]
			}
		}
	}
	return ""
}

// titleFromRepository: "goeasyerp-delivery-planning" → "Delivery Planning"
func titleFromRepository(repo string) string {
	if repo == "" {
		return ""
	}
	name := repo[strings.LastIndex(repo, "/")+1:]
	name = strings.TrimPrefix(strings.ToLower(name), "goeasyerp-")
	words := strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' || r == '.' })
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// prefixFromName: the initials of a name of several words, else its first letters
// ("Delivery Planning" → "dp", "Loyalty" → "loyal")
func prefixFromName(name string) string {
	var words []string
	for _, w := range strings.Fields(strings.ToLower(name)) {
		w = strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				return r
			}
			return -1
		}, w)
		if w != "" {
			words = append(words, w)
		}
	}
	prefix := ""
	if len(words) > 1 {
		for _, w := range words {
			prefix += w[:1]
		}
	} else if len(words) == 1 {
		prefix = words[0]
	}
	if len(prefix) > 5 {
		prefix = prefix[:5]
	}
	if !prefixPattern.MatchString(prefix) {
		return ""
	}
	return prefix
}

// newGUID: a random (version 4) GUID in lower case
func newGUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// isTerminal: input typed by a person (not a pipe or a file)
func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}
