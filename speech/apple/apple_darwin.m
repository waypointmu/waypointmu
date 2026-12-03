// SPDX-License-Identifier: GPL-3.0-or-later
//go:build wpmu_speech && darwin && cgo

// The macOS recognizer: SFSpeechRecognizer (on-device only) fed by an AVAudioEngine input tap.
// Every state change runs on one serial queue per recognizer; reports go to Go through the
// exported wpmuSpeechOn* functions, tagged with the capture's request number so Go can drop
// reports of a cancelled capture.

#import <Foundation/Foundation.h>
#import <AVFoundation/AVFoundation.h>
#import <Speech/Speech.h>
#include <math.h>
#include <stdlib.h>
#include <string.h>
#include "apple.h"

extern void wpmuSpeechOnPartial(int h, int req, char *text);
extern void wpmuSpeechOnFinal(int h, int req, char *text, char *words);
extern void wpmuSpeechOnState(int h, int req, char *state);
extern void wpmuSpeechOnError(int h, int req, char *msg);
extern void wpmuSpeechOnLevel(int h, double level);

static char *dupstr(NSString *s) { return strdup(s ? s.UTF8String : ""); }

@interface WPMURecognizer : NSObject
@property(nonatomic) int handle;
@property(nonatomic) int req;      // the capture reports belong to
@property(nonatomic) int engineGen; // bumped on each start: a pending engine stop for an older one is skipped
@property(nonatomic, strong) dispatch_queue_t q;
@property(nonatomic, strong) SFSpeechRecognizer *rec;
@property(nonatomic, copy) NSString *lang;
@property(nonatomic, strong) AVAudioEngine *engine;
@property(nonatomic, strong) SFSpeechAudioBufferRecognitionRequest *request;
@property(nonatomic, strong) SFSpeechRecognitionTask *task;
@property(nonatomic) BOOL tapped;
@property(nonatomic) BOOL finishing; // endAudio sent, waiting for the final result
@end

@implementation WPMURecognizer

- (void)state:(const char *)s req:(int)req {
	wpmuSpeechOnState(self.handle, req, (char *)s);
}

- (void)fail:(NSString *)msg req:(int)req {
	char *m = dupstr(msg);
	wpmuSpeechOnError(self.handle, req, m);
	free(m);
	[self stopEngineNow];
	self.request = nil;
	self.task = nil;
	self.finishing = NO;
}

- (void)stopEngineNow {
	if (self.engine) {
		if (self.tapped) {
			[self.engine.inputNode removeTapOnBus:0];
			self.tapped = NO;
		}
		[self.engine stop];
	}
}

// stopEngineSoon keeps the microphone open for a moment after an utterance: continuous capture
// starts the next one at once, without reopening the device.
- (void)stopEngineSoon {
	int gen = self.engineGen;
	dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(400 * NSEC_PER_MSEC)), self.q, ^{
		if (gen == self.engineGen && self.request == nil) {
			[self stopEngineNow];
		}
	});
}

- (NSString *)authProblem {
	SFSpeechRecognizerAuthorizationStatus st = [SFSpeechRecognizer authorizationStatus];
	if (st == SFSpeechRecognizerAuthorizationStatusDenied)
		return @"speech recognition is turned off for WaypointMU: turn it on in System Settings > Privacy & Security > Speech Recognition";
	if (st == SFSpeechRecognizerAuthorizationStatusRestricted)
		return @"speech recognition is restricted on this Mac";
	AVAuthorizationStatus mic = [AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio];
	if (mic == AVAuthorizationStatusDenied)
		return @"the microphone is turned off for WaypointMU: turn it on in System Settings > Privacy & Security > Microphone";
	if (mic == AVAuthorizationStatusRestricted)
		return @"the microphone is restricted on this Mac";
	return nil;
}

// authorize asks macOS for speech recognition and the microphone (each only the first time) and
// then runs next on the queue.
- (void)authorize:(int)req then:(void (^)(void))next {
	void (^mic)(void) = ^{
		AVAuthorizationStatus st = [AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio];
		if (st == AVAuthorizationStatusNotDetermined) {
			[AVCaptureDevice requestAccessForMediaType:AVMediaTypeAudio
			                         completionHandler:^(BOOL granted) {
				                         dispatch_async(self.q, next);
			                         }];
			return;
		}
		next();
	};
	if ([SFSpeechRecognizer authorizationStatus] == SFSpeechRecognizerAuthorizationStatusNotDetermined) {
		[SFSpeechRecognizer requestAuthorization:^(SFSpeechRecognizerAuthorizationStatus status) {
			dispatch_async(self.q, mic);
		}];
		return;
	}
	mic();
}

- (void)start:(int)req lang:(NSString *)lang vocab:(NSArray<NSString *> *)vocab {
	self.req = req;
	self.engineGen++;
	[self state:"starting" req:req];
	[self authorize:req
	           then:^{
		           if (req != self.req)
			           return; // cancelled while macOS was asking
		           NSString *why = [self authProblem];
		           if (why) {
			           [self fail:why req:req];
			           return;
		           }
		           [self begin:req lang:lang vocab:vocab];
	           }];
}

- (void)begin:(int)req lang:(NSString *)lang vocab:(NSArray<NSString *> *)vocab {
	if (!self.rec || ![self.lang isEqualToString:lang]) {
		self.rec = lang.length ? [[SFSpeechRecognizer alloc] initWithLocale:[NSLocale localeWithLocaleIdentifier:lang]]
		                       : [[SFSpeechRecognizer alloc] init];
		self.lang = lang;
	}
	if (!self.rec) {
		[self fail:[NSString stringWithFormat:@"speech recognition does not support the language %@", lang] req:req];
		return;
	}
	if (!self.rec.supportsOnDeviceRecognition) {
		[self fail:[NSString stringWithFormat:@"on-device speech recognition is not available for %@ on this Mac: "
		                                      @"WaypointMU never sends your voice to a server. Download the language in "
		                                      @"System Settings > Keyboard > Dictation, or pick another language",
		                                      self.rec.locale.localeIdentifier]
		       req:req];
		return;
	}
	if (!self.rec.isAvailable) {
		[self fail:@"speech recognition is not available right now" req:req];
		return;
	}
	SFSpeechAudioBufferRecognitionRequest *r = [[SFSpeechAudioBufferRecognitionRequest alloc] init];
	r.shouldReportPartialResults = YES;
	r.requiresOnDeviceRecognition = YES;
	r.taskHint = SFSpeechRecognitionTaskHintDictation;
	if (vocab.count)
		r.contextualStrings = vocab;
	if (@available(macOS 13.0, *))
		r.addsPunctuation = NO; // commands, not prose
	self.request = r;
	self.finishing = NO;

	if (!self.engine)
		self.engine = [[AVAudioEngine alloc] init];
	if (!self.tapped) {
		AVAudioInputNode *input = self.engine.inputNode;
		AVAudioFormat *fmt = [input outputFormatForBus:0];
		if (fmt.sampleRate <= 0 || fmt.channelCount == 0) {
			[self fail:@"no microphone was found" req:req];
			return;
		}
		__weak WPMURecognizer *weak = self;
		[input installTapOnBus:0
		            bufferSize:1024
		                format:fmt
		                 block:^(AVAudioPCMBuffer *buf, AVAudioTime *when) {
			                 WPMURecognizer *s = weak;
			                 if (!s)
				                 return;
			                 SFSpeechAudioBufferRecognitionRequest *cur = s.request;
			                 if (cur)
				                 [cur appendAudioPCMBuffer:buf];
			                 if (buf.floatChannelData && buf.frameLength > 0) {
				                 float *d = buf.floatChannelData[0];
				                 double sum = 0;
				                 for (AVAudioFrameCount i = 0; i < buf.frameLength; i++)
					                 sum += d[i] * d[i];
				                 double rms = sqrt(sum / buf.frameLength);
				                 double lvl = rms * 8.0;
				                 wpmuSpeechOnLevel(s.handle, lvl > 1 ? 1 : lvl);
			                 }
		                 }];
		self.tapped = YES;
	}
	if (!self.engine.isRunning) {
		[self.engine prepare];
		NSError *err = nil;
		if (![self.engine startAndReturnError:&err]) {
			[self fail:[NSString stringWithFormat:@"the microphone could not be opened: %@", err.localizedDescription]
			       req:req];
			return;
		}
	}
	__weak WPMURecognizer *weak = self;
	self.task = [self.rec recognitionTaskWithRequest:r
	                                   resultHandler:^(SFSpeechRecognitionResult *result, NSError *error) {
		                                   WPMURecognizer *s = weak;
		                                   if (!s)
			                                   return;
		                                   dispatch_async(s.q, ^{
			                                   [s result:result error:error req:req];
		                                   });
	                                   }];
	[self state:"listening" req:req];
}

- (void)result:(SFSpeechRecognitionResult *)result error:(NSError *)error req:(int)req {
	if (req != self.req || self.request == nil)
		return;
	if (result) {
		NSString *text = result.bestTranscription.formattedString;
		if (!result.isFinal) {
			char *t = dupstr(text);
			wpmuSpeechOnPartial(self.handle, req, t);
			free(t);
			return;
		}
		NSMutableArray *words = [NSMutableArray array];
		for (SFTranscriptionSegment *seg in result.bestTranscription.segments) {
			[words addObject:@{
				@"word" : seg.substring,
				@"conf" : @(seg.confidence),
				@"start" : @(seg.timestamp),
				@"end" : @(seg.timestamp + seg.duration)
			}];
		}
		NSData *json = [NSJSONSerialization dataWithJSONObject:words options:0 error:nil];
		NSString *js = json ? [[NSString alloc] initWithData:json encoding:NSUTF8StringEncoding] : @"[]";
		char *t = dupstr(text), *w = dupstr(js);
		wpmuSpeechOnFinal(self.handle, req, t, w);
		free(t);
		free(w);
		[self finished:req];
		return;
	}
	if (error) {
		// "no speech detected" and a request ended before any speech are not faults
		if ([error.domain isEqualToString:@"kAFAssistantErrorDomain"] && (error.code == 1110 || error.code == 216 || error.code == 203)) {
			[self finished:req];
			return;
		}
		if (self.finishing) {
			[self finished:req];
			return;
		}
		[self fail:[NSString stringWithFormat:@"speech recognition failed: %@", error.localizedDescription] req:req];
	}
}

- (void)finished:(int)req {
	self.request = nil;
	self.task = nil;
	self.finishing = NO;
	[self state:"ready" req:req];
	[self stopEngineSoon];
}

- (void)stop:(int)req {
	if (req != self.req)
		return;
	if (!self.request) {
		// still waiting for permission, or nothing running: nothing to finalise
		self.req++;
		[self state:"ready" req:req];
		[self stopEngineSoon];
		return;
	}
	self.finishing = YES;
	[self.request endAudio];
	[self state:"processing" req:req];
	// a final result that never comes must not leave the recognizer processing
	dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(4 * NSEC_PER_SEC)), self.q, ^{
		if (req == self.req && self.finishing) {
			[self.task cancel];
			[self finished:req];
		}
	});
}

- (void)cancel {
	self.req++; // nothing more is reported for the cancelled capture
	[self.task cancel];
	self.task = nil;
	self.request = nil;
	self.finishing = NO;
	[self stopEngineNow];
}

@end

static NSMutableDictionary<NSNumber *, WPMURecognizer *> *recognizers;
static int lastHandle;

static WPMURecognizer *get(int h) {
	@synchronized([WPMURecognizer class]) {
		return recognizers[@(h)];
	}
}

int wpmuSpeechNew(void) {
	@synchronized([WPMURecognizer class]) {
		if (!recognizers)
			recognizers = [NSMutableDictionary dictionary];
		WPMURecognizer *r = [[WPMURecognizer alloc] init];
		r.handle = ++lastHandle;
		r.q = dispatch_queue_create("waypointmu.speech", DISPATCH_QUEUE_SERIAL);
		recognizers[@(r.handle)] = r;
		return r.handle;
	}
}

char *wpmuSpeechCheck(void) {
	NSDictionary *info = [[NSBundle mainBundle] infoDictionary];
	if (!info[@"NSSpeechRecognitionUsageDescription"] || !info[@"NSMicrophoneUsageDescription"])
		return dupstr(@"speech recognition needs the WaypointMU app (macOS asks the app for permission): "
		              @"open WaypointMU.app rather than running the program from a terminal");
	return NULL;
}

void wpmuSpeechStart(int h, int req, const char *lang, const char *vocab) {
	WPMURecognizer *r = get(h);
	if (!r)
		return;
	NSString *l = [NSString stringWithUTF8String:lang ? lang : ""];
	NSString *v = [NSString stringWithUTF8String:vocab ? vocab : ""];
	NSArray *words = v.length ? [v componentsSeparatedByString:@"\n"] : @[];
	dispatch_async(r.q, ^{
		[r start:req lang:l vocab:words];
	});
}

void wpmuSpeechStop(int h, int req) {
	WPMURecognizer *r = get(h);
	if (!r)
		return;
	dispatch_async(r.q, ^{
		[r stop:req];
	});
}

void wpmuSpeechCancel(int h) {
	WPMURecognizer *r = get(h);
	if (!r)
		return;
	dispatch_sync(r.q, ^{
		[r cancel];
	});
}

void wpmuSpeechClose(int h) {
	WPMURecognizer *r = get(h);
	if (!r)
		return;
	dispatch_sync(r.q, ^{
		[r cancel];
		r.engine = nil;
		r.rec = nil;
	});
}

char *wpmuSpeechLanguage(const char *lang) {
	NSString *l = [NSString stringWithUTF8String:lang ? lang : ""];
	if (l.length)
		return dupstr(l);
	return dupstr([SFSpeechRecognizer new].locale.localeIdentifier ?: NSLocale.currentLocale.localeIdentifier);
}

char *wpmuSpeechOSVersion(void) { return dupstr([[NSProcessInfo processInfo] operatingSystemVersionString]); }
