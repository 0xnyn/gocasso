package icons

import "strings"

// Image returns the image in the box's label for a label text, as a path in the
// style of [Table.IconPath], or an empty string if it has none.
func (c *Container) Image(label string) string {
	for i := range c.Variants {
		v := &c.Variants[i]
		if strings.Contains(label, v.LabelContains) {
			return firstImage(v.CornerLabel, v.Label)
		}
	}
	return firstImage(c.CornerLabel, c.Label)
}

// Images returns the images of the box and its variants, without duplicates.
func (c *Container) Images() []string {
	var out []string
	add := func(image string) {
		for _, have := range out {
			if have == image {
				return
			}
		}
		if image != "" {
			out = append(out, image)
		}
	}
	add(firstImage(c.CornerLabel, c.Label))
	for _, v := range c.Variants {
		add(firstImage(v.CornerLabel, v.Label))
	}
	return out
}

func firstImage(corner *CornerLabel, label string) string {
	if corner != nil && corner.Icon != "" {
		return corner.Icon
	}
	// An HTML label has at most one image: <IMG SCALE="TRUE" SRC="..."/>
	texts := []string{label}
	if corner != nil {
		texts = append(texts, corner.Text)
	}
	for _, text := range texts {
		i := strings.Index(strings.ToLower(text), `src="`)
		if i < 0 {
			continue
		}
		if image, _, ok := strings.Cut(text[i+len(`src="`):], `"`); ok {
			return image
		}
	}
	return ""
}
