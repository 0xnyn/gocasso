package main

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"crypto/sha1" //nolint:gosec // G505: Git's object hash, not a security measure
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/png" // the packs' raster format
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// syncVendor records which pack file each image was made from.
//
// It cannot write the images. The reference rendered them from the packs' SVG
// files with cairosvg, rounded the corners of AWS's service icons and saved
// them with Pillow; no pack has those files, as the recorded matches show. An
// image whose match is "same-bytes" could be taken from the pack as it is. The
// others would need an SVG renderer, and would come out slightly different.
func syncVendor(ctx context.Context, root, dir string) error {
	src, err := readSources(root)
	if err != nil {
		return err
	}
	record := vendorRecord{Files: map[string]packFile{}, Diagrams: map[string]string{}}
	for _, provider := range []string{"aws", "azure", "gcp"} {
		if err := record.addProvider(ctx, root, dir, provider, src.Reference.SHA256); err != nil {
			return fmt.Errorf("%s: %w", provider, err)
		}
	}
	if err := record.addDiagrams(ctx, root, src.Reference.SHA256); err != nil {
		return fmt.Errorf("mingrammer/diagrams: %w", err)
	}
	src.Vendor = record
	return src.write(root)
}

func (r *vendorRecord) addProvider(ctx context.Context, root, dir, provider string, needed map[string]string) error {
	var members []packMember
	contents := map[string]bool{} // hashes of all pack files
	pixels := map[string]bool{}   // hashes of the pixels of large PNG files
	for _, p := range packs() {
		if p.provider != provider {
			continue
		}
		file := filepath.Join(dir, path.Base(p.url))
		size, err := fetch(ctx, p, file)
		if err != nil {
			return err
		}
		archive, err := zip.OpenReader(file)
		if err != nil {
			return err
		}
		count, err := scanPack(&archive.Reader, p, &members, contents, pixels)
		if closeErr := archive.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return fmt.Errorf("%s: %w", p.id, err)
		}
		r.Packs = append(r.Packs, packRecord{p.id, p.provider, p.url, p.sha256, size, count})
	}

	names, err := nameIcons(members)
	if err != nil {
		return err
	}
	for img, sum := range needed {
		m, ok := names[strings.TrimSuffix(strings.TrimPrefix(img, provider+"/"), ".png")]
		// The reference's importer leaves these two folders alone
		folder := path.Base(path.Dir(img))
		if !strings.HasPrefix(img, provider+"/") || !ok || folder == "retired" || folder == "terravision" {
			continue
		}
		f := packFile{Pack: m.pack, Member: m.member, Kind: m.kind, Match: matchRender}
		if contents[sum] {
			f.Match = matchBytes
		} else {
			data, err := fs.ReadFile(os.DirFS(filepath.Join(root, iconsDir)), img)
			if err != nil {
				return err
			}
			own, err := pixelHash(data)
			if err != nil {
				return fmt.Errorf("%s: %w", img, err)
			}
			if pixels[own] {
				f.Match = matchPixels
			}
		}
		r.Files[img] = f
	}
	return nil
}

// fetch downloads a pack unless the file is there, checks its hash and returns
// its size.
func fetch(ctx context.Context, p pack, file string) (int64, error) {
	data, readErr := os.ReadFile(file) //nolint:gosec // G304: the download directory is the maintainer's own argument
	if readErr != nil {
		var err error
		if data, err = get(ctx, p.url); err != nil {
			return 0, err
		}
	}
	if sum := hash(data); sum != p.sha256 {
		return 0, fmt.Errorf("%s has SHA-256 %s, not %s: the vendor changed the pack, or %s is damaged", p.url, sum, p.sha256, file)
	}
	if readErr != nil {
		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			return 0, err
		}
		if err := os.WriteFile(file, data, 0o600); err != nil { //nolint:gosec // G703: as above
			return 0, err
		}
	}
	return int64(len(data)), nil
}

func get(ctx context.Context, url string) ([]byte, error) {
	const most = 100 << 20
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return nil, err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, response.Status)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, most+1))
	if err == nil && len(data) > most {
		err = fmt.Errorf("%s is larger than %d bytes", url, most)
	}
	return data, err
}

// packMember is an icon in a pack: its SVG file and the name that the
// reference's importer gives it.
type packMember struct {
	pack, member string
	folder, name string
	kind         string
}

// scanPack adds the icons of a pack to members and the hashes of its files to
// contents and pixels. It returns the number of icons.
func scanPack(archive *zip.Reader, p pack, members *[]packMember, contents, pixels map[string]bool) (int, error) {
	count := 0
	for _, f := range archive.File {
		if !isImage(f.Name) || strings.Contains(f.Name, "__MACOSX") {
			continue
		}
		if m, ok := importedAs(p.provider, f.Name); ok {
			m.pack = p.id
			*members = append(*members, m)
			count++
		}
		data, err := readMember(f)
		if err != nil {
			return 0, fmt.Errorf("%s: %w", f.Name, err)
		}
		contents[hash(data)] = true
		if path.Ext(f.Name) != ".png" {
			continue
		}
		// The reference's images are 256 or 512 pixels wide
		config, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return 0, fmt.Errorf("%s: %w", f.Name, err)
		}
		if config.Width != 256 && config.Width != 512 {
			continue
		}
		sum, err := pixelHash(data)
		if err != nil {
			return 0, fmt.Errorf("%s: %w", f.Name, err)
		}
		pixels[sum] = true
	}
	return count, nil
}

func readMember(f *zip.File) ([]byte, error) {
	const most = 10 << 20
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(r, most+1))
	if closeErr := r.Close(); err == nil {
		err = closeErr
	}
	if err == nil && len(data) > most {
		err = fmt.Errorf("larger than %d bytes", most)
	}
	return data, err
}

// pixelHash returns a hash of an image's size and visible pixels.
func pixelHash(data []byte) (string, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	b := img.Bounds()
	// Premultiplied, so that the colour under transparent pixels does not count
	flat := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(flat, flat.Rect, img, b.Min, draw.Src)
	return hash(append(fmt.Appendf(nil, "%dx%d ", b.Dx(), b.Dy()), flat.Pix...)), nil
}

// importedAs says which icon the reference's importer makes from a pack file,
// if any. It follows aws_entries, azure_entries and gcp_entries in
// scripts/import_icons.py.
func importedAs(provider, member string) (packMember, bool) {
	none := packMember{}
	if path.Ext(member) != ".svg" {
		return none, false
	}
	parts := strings.Split(member, "/")
	stem := strings.TrimSuffix(path.Base(member), ".svg")
	icon := func(folder, name, kind string) (packMember, bool) {
		return packMember{member: member, folder: folder, name: name, kind: kind}, true
	}
	// from returns the nth part from the end, counting from 1
	from := func(n int) string {
		if n > len(parts) {
			return ""
		}
		return parts[len(parts)-n]
	}
	switch provider {
	case "aws":
		if strings.HasSuffix(stem, "_Dark") {
			return none, false
		}
		switch {
		case strings.Contains(member, "Architecture-Service-Icons_") && from(2) == "64":
			return icon(clean(from(3)), awsName(stem), "service")
		case strings.Contains(member, "Resource-Icons_"):
			i := slices.IndexFunc(parts, func(p string) bool { return strings.HasPrefix(p, "Res_") })
			return icon(clean(parts[i]), awsName(stem), "resource") // the file itself starts with Res_
		case strings.Contains(member, "Category-Icons_") && strings.HasSuffix(from(2), "_64"):
			return icon("category", awsName(stem), "category")
		case strings.Contains(member, "Architecture-Group-Icons_"):
			return icon("group", awsName(stem), "group")
		}
	case "azure":
		if from(3) == "Icons" {
			name := regexp.MustCompile(`^\d+-icon-service-`).ReplaceAllString(stem, "")
			return icon(clean(from(2)), clean(name), "service")
		}
	case "gcp":
		kind := map[string]string{"Category Icons": "category", "Unique Icons": "unique"}[parts[0]]
		if len(parts) == 4 && kind != "" && parts[2] == "SVG" {
			return icon(kind, clean(parts[1]), kind)
		}
	}
	return none, false
}

// clean is the importer's clean: Arch_Networking-Content-Delivery becomes
// networking-content-delivery.
func clean(text string) string {
	text = regexp.MustCompile(`^(Arch|Res|Arch-Category)_`).ReplaceAllString(text, "")
	text = regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(text), "-")
	return strings.Trim(text, "-")
}

// awsName is the importer's aws_name: Res_Amazon-EC2_Elastic-IP-Address_48_Light
// becomes ec2-elastic-ip-address.
func awsName(stem string) string {
	for _, step := range []struct{ pattern, with string }{
		{`^(Arch|Res|Arch-Category)_`, ""},
		{`_(16|32|48|64)(@5x)?(_Light)?$`, ""},
		{`^(Amazon|AWS)-`, ""},
		{`_(Amazon|AWS)-`, "_"},
	} {
		stem = regexp.MustCompile(step.pattern).ReplaceAllString(stem, step.with)
	}
	return clean(stem)
}

// nameIcons returns the pack files by icon name, folder/name. It is the
// importer's plan, which decides what happens when two files have one name.
func nameIcons(members []packMember) (map[string]packMember, error) {
	slices.SortStableFunc(members, func(a, b packMember) int {
		rank := func(m packMember) int {
			if m.kind == "service" {
				return 0
			}
			return 1
		}
		return cmp.Or(rank(a)-rank(b), strings.Compare(a.member, b.member))
	})
	numbered := regexp.MustCompile(`^(\d+)-`)
	found := map[string]packMember{}
	for _, m := range members {
		key := m.folder + "/" + m.name
		if have, ok := found[key]; ok && m.kind == "resource" && have.kind == "service" {
			key += "-resource"
		}
		if number := numbered.FindStringSubmatch(path.Base(m.member)); number != nil {
			if _, ok := found[key]; ok {
				key += "-" + number[1]
			}
		}
		if have, ok := found[key]; ok {
			return nil, fmt.Errorf("%s and %s are both called %s", have.member, m.member, key)
		}
		found[key] = m
	}
	return found, nil
}

// diagramsCommit is a commit of mingrammer/diagrams, the project that
// TerraVision took its first images from.
const diagramsCommit = "5a9e8af2d4e48ae2bbd002a4c0ca714d5b9219e1"

// addDiagrams looks for the images that are not from a pack in
// mingrammer/diagrams, by Git's hash of the content.
func (r *vendorRecord) addDiagrams(ctx context.Context, root string, needed map[string]string) error {
	data, err := get(ctx, "https://api.github.com/repos/mingrammer/diagrams/git/trees/"+diagramsCommit+"?recursive=1")
	if err != nil {
		return err
	}
	var tree struct {
		Truncated bool `json:"truncated"`
		Tree      []struct {
			Path string `json:"path"`
			SHA  string `json:"sha"`
		} `json:"tree"`
	}
	if err := json.Unmarshal(data, &tree); err != nil {
		return err
	}
	if tree.Truncated {
		return errors.New("GitHub returned only a part of the file list")
	}
	files := map[string]string{}
	for _, f := range tree.Tree {
		if strings.HasPrefix(f.Path, "resources/") {
			files[f.SHA] = f.Path
		}
	}
	for img := range needed {
		if _, ok := r.Files[img]; ok {
			continue
		}
		data, err := fs.ReadFile(os.DirFS(filepath.Join(root, iconsDir)), img)
		if err != nil {
			return err
		}
		sum := sha1.Sum(append(fmt.Appendf(nil, "blob %d\x00", len(data)), data...)) //nolint:gosec // G401: as above
		if theirs := files[hex.EncodeToString(sum[:])]; theirs != "" {
			r.Diagrams[img] = theirs
		}
	}
	return nil
}
