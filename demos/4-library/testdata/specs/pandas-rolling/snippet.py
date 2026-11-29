import pandas as pd

def despike(series: pd.Series) -> pd.Series:
    """Replace spikes with the rolling median of the last hour."""
    median = series.rolling(6, min_periods=1).median()
    spikes = (series - median).abs() > 5
    return series.mask(spikes, median)
