#import <CoreGraphics/CoreGraphics.h>
#import <Foundation/Foundation.h>
#import <ImageIO/ImageIO.h>
#import <Vision/Vision.h>
#include <stdlib.h>
#include <string.h>

#include "visionBridge.h"

char *hindsightRecognizeText(const unsigned char *imageBytes,
                             unsigned long imageLength,
                             double *averageConfidence, char **errorMessage) {
  @autoreleasepool {
    *averageConfidence = 0.0;
    *errorMessage = NULL;

    NSData *imageData = [NSData dataWithBytes:imageBytes length:imageLength];
    CGImageSourceRef imageSource =
        CGImageSourceCreateWithData((__bridge CFDataRef)imageData, NULL);
    if (imageSource == NULL) {
      *errorMessage = strdup("could not decode image data");
      return NULL;
    }
    CGImageRef image = CGImageSourceCreateImageAtIndex(imageSource, 0, NULL);
    CFRelease(imageSource);
    if (image == NULL) {
      *errorMessage = strdup("could not create image from data");
      return NULL;
    }

    VNRecognizeTextRequest *request = [[VNRecognizeTextRequest alloc] init];
    request.recognitionLevel = VNRequestTextRecognitionLevelAccurate;
    request.usesLanguageCorrection = YES;

    VNImageRequestHandler *handler =
        [[VNImageRequestHandler alloc] initWithCGImage:image options:@{}];
    NSError *error = nil;
    BOOL performed = [handler performRequests:@[ request ] error:&error];
    CGImageRelease(image);
    if (!performed) {
      const char *description = error.localizedDescription.UTF8String;
      *errorMessage =
          strdup(description != NULL ? description : "vision request failed");
      return NULL;
    }

    NSMutableArray<NSString *> *lines = [NSMutableArray array];
    double confidenceSum = 0.0;
    NSUInteger observationCount = 0;
    for (VNRecognizedTextObservation *observation in request.results) {
      VNRecognizedText *topCandidate =
          [[observation topCandidates:1] firstObject];
      if (topCandidate == nil) {
        continue;
      }
      [lines addObject:topCandidate.string];
      confidenceSum += topCandidate.confidence;
      observationCount++;
    }
    if (observationCount > 0) {
      *averageConfidence = confidenceSum / (double)observationCount;
    }
    NSString *joined = [lines componentsJoinedByString:@"\n"];
    const char *joinedUTF8 = joined.UTF8String;
    return strdup(joinedUTF8 != NULL ? joinedUTF8 : "");
  }
}
