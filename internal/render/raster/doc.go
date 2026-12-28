// Package raster draws a laid-out scene as pixels (PNG, JPEG, GIF, BMP, TIFF)
// and as PDF. Both draw the shapes of [render.Draw] themselves, with the
// bundled font; nothing is converted from SVG.
//
// canvas turns the calls of [render.Draw] into filled and stroked outlines,
// glyphs and pictures. A pen puts those on a picture (pixels) or a page (sheet).
//
// Allowed imports from this module: render, graph, scene, layout, style, icons.
// Its tests also import engine, engine/enginetest and render/svg.
package raster
