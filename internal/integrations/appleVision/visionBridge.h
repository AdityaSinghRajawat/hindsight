#ifndef HINDSIGHT_VISION_BRIDGE_H
#define HINDSIGHT_VISION_BRIDGE_H

// Recognizes text in an encoded image (PNG/JPEG/HEIC/WebP — anything
// CGImageSource decodes). Returns a malloc'd UTF-8 string of newline-joined
// lines the caller must free. On failure returns NULL and sets errorMessage
// to a malloc'd description the caller must free.
char *hindsightRecognizeText(const unsigned char *imageBytes,
                             unsigned long imageLength,
                             double *averageConfidence, char **errorMessage);

#endif
