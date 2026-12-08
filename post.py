#!/usr/bin/env python3

# Post-processing script for camera recordings
# This script imports BRAW files into DaVinci Resolve and creates a multicam sequence

from fileinput import filename
import sys
import os
import time
import datetime
import json
import argparse
from pathlib import Path
import subprocess
import threading


# Parse command line arguments
parser = argparse.ArgumentParser(description='Post-process camera recordings')
parser.add_argument('input_left', help='Path to the left video file')
parser.add_argument('input_right', help='Path to the right video file')
parser.add_argument('output_path', help='Path to save the processed project')
args = parser.parse_args()

print(f"Processing recordings from {args.input_left} and {args.input_right}")
print(f"Output will be saved to {args.output_path}")

def connect_to_resolve():
    """
    Connect to DaVinci Resolve and get the Project Manager.
    Returns a tuple of (resolve, projectManager) on success.
    Exits the script on failure.
    """
    try:
        import DaVinciResolveScript as dvr_script
        print("Successfully imported DaVinciResolveScript module")
        # Try to connect to Resolve
        print("Attempting to connect to DaVinci Resolve...")
        resolve = dvr_script.scriptapp("Resolve")
        
        if resolve is None:
            print("Error: Could not connect to DaVinci Resolve.")
            print("Make sure DaVinci Resolve is running before executing this script.")
            sys.exit(1)
        else:
            print("Successfully connected to DaVinci Resolve")
            
    except ImportError as e:
        print(f"Error importing DaVinciResolveScript: {e}")
        print("Please check if DaVinci Resolve is installed correctly.")
        sys.exit(1)
    except Exception as e:
        print(f"Unexpected error: {e}")
        sys.exit(1)

    # Get the project manager
    try:
        print("Attempting to get Project Manager...")
        projectManager = resolve.GetProjectManager()
        if projectManager is None:
            print("Error: Could not get Project Manager.")
            sys.exit(1)
        else:
            print("Successfully got Project Manager")
    except Exception as e:
        print(f"Error getting Project Manager: {e}")
        sys.exit(1)
        
    return resolve, projectManager

# Add DaVinci Resolve scripting module path
script_path = "/Library/Application Support/Blackmagic Design/DaVinci Resolve/Developer/Scripting/Modules"

if os.path.exists(script_path):
    print(f"Found DaVinci Resolve scripting module at: {script_path}")
    sys.path.append(script_path)
else:
    print("Error: Could not find DaVinci Resolve scripting module.")
    print("Please make sure DaVinci Resolve is installed.")
    print("You may need to manually specify the path to the scripting module.")
    sys.exit(1)

# ------------------------------------------------------------------
# Convert a float number of seconds into a timecode string.
# ------------------------------------------------------------------
def float_to_timecode(seconds: float) -> str:
    hours = int(seconds // 3600)
    minutes = int((seconds % 3600) // 60)
    secs = seconds % 60
    return f"{hours:02d}:{minutes:02d}:{secs:06.3f}"


#  Replace video files in OTIO and update durations 
def replace_videos_in_otio(
    otio_file, 
    video1_replacement, 
    video2_replacement, 
    new_duration_seconds=None,
    new_start_seconds=None,
    offset=0
):
    """
    Replace Video1.braw and Video2.braw with new video files and update durations.
    Updates both video and audio tracks.
    
    Args:
        otio_file: Path to the OTIO file
        video1_replacement: Path to new file replacing Video1.braw
        video2_replacement: Path to new file replacing Video2.brawz
        new_duration_seconds: New duration in seconds (optional)
        new_start_seconds: New start time in seconds (optional)
        offset: Offset in seconds to apply to second video/audio (optional)
    """
    # Load the OTIO file
    with open(otio_file, 'r') as f:
        otio_data = json.load(f)
    
    # Calculate duration in frames
    timeline_fps = 60.0
    media_fps = 60.0
    print("offset:", offset)
    
    if new_duration_seconds is not None:
        duration_timeline = int(new_duration_seconds * timeline_fps)
        duration_media = int(new_duration_seconds * media_fps)
        
    if new_start_seconds is not None:
        start_timeline = int(new_start_seconds * timeline_fps)
        start_media = int(new_start_seconds * media_fps)
    
    # Get the tracks
    tracks = otio_data['tracks']['children']
    
    # Process all tracks
    for track in tracks:
        replacement = None
        target_name = None
        apply_offset = False
        
        # Determine replacement based on track name
        if track['name'] in ['Video 1', 'Audio 1']:
            replacement = video1_replacement
            target_name = 'Video1.braw'
        elif track['name'] in ['Video 2', 'Audio 2']:
            replacement = video2_replacement
            target_name = 'Video2.braw'
            apply_offset = True
            
        if replacement:
            for clip in track['children']:
                # Handle Clips
                if clip.get('OTIO_SCHEMA') == 'Clip.2':
                    # Check if this is a clip we need to replace
                    if clip['name'] == target_name:
                        new_name = os.path.basename(replacement)
                        
                        # Update clip name
                        clip['name'] = new_name
                        
                        # Update duration if specified
                        if new_duration_seconds is not None:
                            clip['source_range']['duration']['value'] = duration_timeline
                            
                        # Update start time if specified
                        if new_start_seconds is not None:
                            current_start_timeline = start_timeline
                            if apply_offset:
                                current_start_timeline += int(offset * timeline_fps)
                            clip['source_range']['start_time']['value'] = current_start_timeline
                        
                        # Update media reference
                        media_ref = clip['media_references']['DEFAULT_MEDIA']
                        media_ref['name'] = new_name
                        media_ref['target_url'] = replacement
                        
                        if new_duration_seconds is not None:
                            media_ref['available_range']['duration']['value'] = duration_media
                            
                        if new_start_seconds is not None:
                            current_start_media = start_media
                            if apply_offset:
                                current_start_media += int(offset * media_fps)
                            media_ref['available_range']['start_time']['value'] = current_start_media
                
                # Handle Gaps (update duration if needed)
                elif clip.get('OTIO_SCHEMA') == 'Gap.1':
                    if new_duration_seconds is not None:
                        clip['source_range']['duration']['value'] = duration_timeline
    
    # Save modified OTIO file
    output_file = os.path.splitext(otio_file)[0] + '_modified.otio'
    with open(output_file, 'w') as f:
        json.dump(otio_data, f, indent=4)
    
    print(f"Modified OTIO file saved as {output_file}")

# Find overlapping clips
def find_overlaps(clips):
    overlaps = []
    for i in range(len(clips)):
        a = clips[i]
        ast = a.GetSourceStartTime()
        aet = a.GetSourceEndTime()
        an = getattr(a, 'GetName', lambda: f'clip_{i}')()
        for j in range(i+1, len(clips)):
            b = clips[j]
            bst = b.GetSourceStartTime()
            bet = b.GetSourceEndTime()
            bn = getattr(b, 'GetName', lambda: f'clip_{j}')()
            if ast < bet and bst < aet:  # overlap condition
                ov_start = max(ast, bst)
                ov_end = min(aet, bet)
                ov_dur = ov_end - ov_start
                offset_a = ov_start - ast
                offset_b = ov_start - bst
                overlaps.append((i, j, an, bn, ov_start, ov_end, ov_dur, offset_a, offset_b))
    return overlaps


# Parse the input file to get matching recordings
def parse_input_file(file_path):
    recordings = {}
    current_recording = None
    
    with open(file_path, 'r') as f:
        for line in f:
            line = line.strip()
            if not line:
                current_recording = None
                continue
                
            if line.startswith("Recording:"):
                current_recording = line.split("Recording:")[1].strip()
                recordings[current_recording] = []
            elif current_recording:
                recordings[current_recording].append(line)
    
    return recordings

def available_version_directory(base_directory, filename):
    if not os.path.lexists(os.path.join(base_directory, filename)):
        return base_directory

    version = 2
    while True:
        version_directory = os.path.join(base_directory, f"v{version}")
        if not os.path.lexists(version_directory):
            return version_directory
        if os.path.isdir(version_directory) and not os.listdir(version_directory):
            return version_directory
        version += 1


# Main processing function
def process_recordings():

    # get current working directory
    cwd = os.getcwd()
    print(f"Current working directory: {cwd}")


    # Connect to DaVinci Resolve and get Project Manager
    resolve, projectManager = connect_to_resolve()

  # check if files exist
    if not os.path.exists(args.input_left):
        print(f"Error: Left input file does not exist: {args.input_left}")
        sys.exit(1)
    if not os.path.exists(args.input_right):
        print(f"Error: Right input file does not exist: {args.input_right}")
        sys.exit(1)

    input_filename = os.path.basename(args.input_left)
    filename_parts = os.path.splitext(input_filename)[0].split("_")
    if len(filename_parts) < 3 or not filename_parts[0] or not filename_parts[1]:
        print(f"Error: Input filename does not contain a valid recording ID: {input_filename}")
        sys.exit(1)

    targetFilename = "_".join(filename_parts[:-1])
    exportClipName = targetFilename
    fileExtension = ".mp4"
    baseTargetDirectory = os.path.join(args.output_path, filename_parts[0], filename_parts[1])
    targetDirectory = available_version_directory(baseTargetDirectory, exportClipName + fileExtension)
    exportedFilePath = os.path.join(targetDirectory, exportClipName + fileExtension)
    if os.path.lexists(exportedFilePath):
        print(f"Error: Output file already exists; refusing to overwrite: {exportedFilePath}")
        sys.exit(1)
        
    # Create a new project
    project_name = f"Processed_{datetime.datetime.now().strftime('%Y%m%d_%H%M%S')}"
    print(f"Creating new project: {project_name}")
    project = projectManager.CreateProject(project_name)
    if project is None:
        print("Error: Could not create new project.")
        sys.exit(1)
    else:
        print("Successfully created new project")
    
    project.SetSetting("timelineFrameRate", "60")  # Set timeline frame rate to 60 fps

    # Import media files into the project
    media_pool = project.GetMediaPool()
    


    print(f"Importing left video file: {args.input_left}")
    left_clip = media_pool.ImportMedia([args.input_left])
    if left_clip is None or len(left_clip) == 0:
        print("Error: Failed to import left video file.")
        sys.exit(1)
    else:
        print("Successfully imported left video file")
    
    print(f"Importing right video file: {args.input_right}")
    right_clip = media_pool.ImportMedia([args.input_right])
    if right_clip is None or len(right_clip) == 0:
        print("Error: Failed to import right video file.")
        sys.exit(1)
    else:
        print("Successfully imported right video file")

    #see if target directory exists, if not create it
    if not os.path.exists(args.output_path):
        print(f"Output directory does not exist. Creating: {args.output_path}")
        os.makedirs(args.output_path)
    os.makedirs(targetDirectory, exist_ok=True)
        
    # Create a temporary timeline and append clips to it
    tempTimeline = media_pool.CreateEmptyTimeline('1 Temp Timeline')
    if tempTimeline is None:
        print("Error: Could not create temporary timeline.")
        sys.exit(1)
    else:
        print("Successfully created temporary timeline")

    # Append clips to the timeline
    media_pool.AppendToTimeline(left_clip + right_clip)
    
    #  Get clips from the timeline and find overlaps
    clipsFromTempTimeline = tempTimeline.GetItemListInTrack('video', 1)

    # Find matching files and calculate offsets
    for clip in clipsFromTempTimeline:
        start = clip.GetSourceStartTime()
        end = clip.GetSourceEndTime()
        print('Clip: ',clip.GetName() , 'from: ',float_to_timecode(start),'  to: ',float_to_timecode(end), 'Duration: ',float_to_timecode(end-start))


    overlaps = find_overlaps(clipsFromTempTimeline)

    # only one overlap should be present, but we will take the longest one if there are multiple
    longest_overlap = None
    if len(overlaps) == 0:
        print("No overlaps found between clips. Cannot proceed with synchronization.")
        sys.exit(1)
    elif len(overlaps) == 1:
        i, j, an, bn, ov_start, ov_end, ov_dur, offset_a, offset_b = overlaps[0]
        print(f"Found one overlap: {an} <-> {bn} from {float_to_timecode(ov_start)} to {float_to_timecode(ov_end)} with duration: {float_to_timecode(ov_dur)} and offsets: {float_to_timecode(offset_a)}, {float_to_timecode(offset_b)}")
        longest_overlap = overlaps[0]
    else:
        print(f"Found multiple overlaps between clips. Will use the longest one for synchronization.")
        for overlap in overlaps:
            i, j, an, bn, ov_start, ov_end, ov_dur, offset_a, offset_b = overlap
            print(f"Found overlap: {an} <-> {bn} from {float_to_timecode(ov_start)} to {float_to_timecode(ov_end)} with duration: {float_to_timecode(ov_dur)} and offsets: {float_to_timecode(offset_a)}, {float_to_timecode(offset_b)}")
            if longest_overlap is None or ov_dur > longest_overlap[6]:
                longest_overlap = overlap       

    if longest_overlap:
        i, j, an, bn, ov_start, _, ov_dur, offset_a, _ = longest_overlap
        print(f"Longest overlap: {an} <-> {bn} with duration: {float_to_timecode(ov_dur)}")
        
        # Get the clips involved in the overlap
        clip_a = clipsFromTempTimeline[i]
        clip_b = clipsFromTempTimeline[j]
        
        # Get file paths
        path_a = clip_a.GetMediaPoolItem().GetClipProperty('File Path')
        path_b = clip_b.GetMediaPoolItem().GetClipProperty('File Path')
        
        # Determine which is left and which is right
        if path_a == args.input_left or an == os.path.basename(args.input_left):
            # clip_a is left, clip_b is right
            clip_left_path = path_a
            clip_right_path = path_b
            # Calculate correct offset (may need to negate)
            offset = offset_a
        else:
            # clip_b is left, clip_a is right
            clip_left_path = path_b
            clip_right_path = path_a
            # Calculate correct offset (may need to negate)
            offset = -offset_a  # Negate offset since clips are swapped
        
        print(f"Using files: Left={clip_left_path}, Right={clip_right_path}")
        
        # Call replace_videos_in_otio with correct mapping
        replace_videos_in_otio(
            os.path.join(cwd, "TimelineNew600.otio"),
            clip_left_path,
            clip_right_path,
            ov_dur,
            ov_start,
            offset
        )

    print('Creating final project...')

    importOptions = {
        "timelineName" : "Final Timeline",
        "importSourceClips" : True,
        "sourceClipsPath" : os.path.join(cwd, "watch"),  # Use left clip path for source clips (both left and right will be imported)',
        }
    finalTimeline = media_pool.ImportTimelineFromFile(os.path.join(cwd, "TimelineNew600_modified.otio"), importOptions)





    print(f"Target directory for rendered file: {targetDirectory}")

    #Setup render format and codec
    renderFormats = project.GetRenderFormats()
    #Print availeble formats
    #print(renderFormats)
    codecFormats = project.GetRenderCodecs("MP4")
    #print(codecFormats)
    format = "MP4"
    codec = "H264"

    project.SetCurrentRenderFormatAndCodec(format, codec)

    # Setup render export parameters
    TimecodeIn = finalTimeline.GetStartFrame()
    print ("Timecode In: ", TimecodeIn)
    TimecodeOut = finalTimeline.GetEndFrame()
    print ("Timecode Out: ", TimecodeOut)   

    settings = {
            "CustomName": exportClipName,
            "TargetDir": targetDirectory,
            "MarkIn": TimecodeIn,
            "MarkOut": TimecodeOut,
            "ExportVideo": True, 
            "ExportAudio": True,
            "FormatWidth": 1920,
            "FormatHeight": 1080,
            "Audio Codec": "lpcm",
            "AudioBitDepth": 16,
            "ColorSpaceTag": "Rec.709",
            "GammaTag": "Rec.709",
            # // The settings below in the settings array doesn't work. Apparently the Resolve Python API doesn't support setting interlaced options.
            # // Render settings always default to progressive. If you need interlaced you can load a preset instead using a script, instead of scripting the settings.
            #"FieldRendering": True,
            #"FieldOrder": "TopFieldFirst",
            #"FrameRate": 60,
            #"PixelAspectRatio": "square",
            #"VideoQuality": 0, # 0 is automatic, other values treated as bitrate
        }
    project.SetRenderSettings(settings)

    #Import and load timecode burn-in preset from current working directory. This preset should be created in the Resolve GUI and exported to the current working directory before running the script. The preset should be set up to burn in timecode using the "Timecode In" and "Timecode Out" settings specified above.
    burn_in_preset_path = os.path.join(cwd, "burnTC.xml")
    resolve.ImportBurnInPreset(burn_in_preset_path)
    project.LoadBurnInPreset('burnTC')


    ct = project.GetCurrentTimeline()
    print("Current Timeline: ", ct.GetName())
    # Add current timeline to render cue
    project.AddRenderJob()

    # Get RenderJob ID of the last item in the render cue. This should be the same render job as in the previous command.
    jobs = project.GetRenderJobList()
    print("Current Render Jobs: ", jobs)
    lastJob = jobs[-1]
    lastJobID = lastJob.get("JobId")
    print(lastJobID)

    # Start Rendering
    project.StartRendering(lastJobID)

    # Setup tracking of render progress.

    wasCancelled = False
    renderingComplete = False
    percentage = 0

    # Loop to track render progress. If job is cancelled, the script is 
    while percentage < 100:
        jobStatus = project.GetRenderJobStatus(lastJobID)
        print(project.GetRenderJobStatus(lastJobID))
        
        if jobStatus.get("JobStatus") == "Cancelled":
            wasCancelled = True
            break

        percentage = jobStatus.get("CompletionPercentage")
        print("Rendering is " + str(percentage) + "%" + " complete.")
        time.sleep(2) #This should reduce performance cost. Also the API doesn't seem update as often as the GUI, so its just a waste of resources to do it as fast as possible.
        

    # Confirmation of Render completion
    print(project.GetRenderJobStatus(lastJobID))
    if jobStatus.get("JobStatus") == "Completed":
            renderingComplete = True
            print("Rendering Complete: " + renderingComplete)

    # After Rendering. Exits script if rendering was cancelled.
    if wasCancelled:
        print("Rendering job was cancelled!")
        sys.exit()

    elif renderingComplete: 
        print("Rendering Complete!!")

    #Check Rendered file
    exportedFileName = exportClipName + fileExtension
    print(exportedFilePath)

    #Check if exported file exists before trying to upload. Exit script if file doesn't exist

    exportfileExists = os.path.isfile(exportedFilePath)
    print(f"Exported file exists: {exportfileExists}")
                
    if not exportfileExists:
        print("File does not exist")
        sys.exit()

    print(f"Closing project: {project.GetName()}")
    projectManager.CloseProject(project)


    media_pool.DeleteTimelines(...)  # Clean up temporary timeline
    oldprojects = projectManager.GetProjectListInCurrentFolder()
    for oldproject in oldprojects:
        print(f"Deleting old project: {oldproject}")
        projectManager.DeleteProject(oldproject)   
    

# Run the main processing function
if __name__ == "__main__":
    process_recordings()
