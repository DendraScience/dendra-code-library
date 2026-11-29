import pandas as pd

def smooth(df):
    """Hourly mean of 10-minute water temperature."""
    return df["water_temp"].resample("1h").mean()
